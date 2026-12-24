package comms

import (
	"context"
	"encoding/json"
	"fmt"
	stdlog "log"
	"sync"
	"time"

	"github.com/opentracing/opentracing-go/log"
	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

// Response is the transport-neutral reply requested by command and game logic.
type Response = platform.Response

type MessageHandler struct {
	ResponseCh chan Response
	Adapter    platform.Adapter
	Cache      cache.Cache

	seqMu    sync.Mutex
	expected map[string]uint64
	pending  map[string]map[uint64]*Response
	nextSeq  map[string]uint64

	dispatchMu    sync.Mutex
	channelQueues map[string]*responseQueue
	sendSlots     chan struct{}
	workers       sync.WaitGroup

	// sendOverride is used in tests to bypass adapter calls.
	sendOverride func(*Response)
}

type responseQueue struct {
	items []*Response
	wake  chan struct{}
}

func (h *MessageHandler) StartMessageHandler(ctx context.Context) <-chan struct{} {
	h.expected = make(map[string]uint64)
	h.pending = make(map[string]map[uint64]*Response)
	h.nextSeq = make(map[string]uint64)
	h.channelQueues = make(map[string]*responseQueue)
	h.sendSlots = make(chan struct{}, 16)
	done := make(chan struct{})
	go func() {
		defer func() {
			h.workers.Wait()
			close(done)
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case r, ok := <-h.ResponseCh:
				if !ok {
					return
				}
				func(resp Response) {
					defer func() {
						if rec := recover(); rec != nil {
							stdlog.Printf("message handler panic: %v", rec)
						}
					}()
					h.enqueueAndSend(ctx, &resp)
				}(r)
			}
		}
	}()
	return done
}

// enqueueAndSend sequences messages per channel and dispatches them in order.
func (h *MessageHandler) enqueueAndSend(ctx context.Context, r *Response) {
	ch := r.ReplyChannelId

	h.seqMu.Lock()
	if r.Seq == 0 {
		if h.nextSeq == nil {
			h.nextSeq = make(map[string]uint64)
		}
		h.nextSeq[ch]++
		r.Seq = h.nextSeq[ch]
	}
	if _, ok := h.pending[ch]; !ok {
		h.pending[ch] = make(map[uint64]*Response)
	}
	h.pending[ch][r.Seq] = r
	if _, ok := h.expected[ch]; !ok {
		h.expected[ch] = 1
	}

	next := h.expected[ch]
	ready := make([]*Response, 0, 1)
	for {
		resp, ok := h.pending[ch][next]
		if !ok {
			break
		}
		delete(h.pending[ch], next)
		h.expected[ch] = next + 1
		ready = append(ready, resp)
		next++
	}
	h.seqMu.Unlock()
	for _, response := range ready {
		h.dispatch(ctx, response)
	}
}

func (h *MessageHandler) dispatch(ctx context.Context, response *Response) {
	channel := response.ReplyChannelId
	h.dispatchMu.Lock()
	if h.channelQueues == nil {
		h.channelQueues = make(map[string]*responseQueue)
	}
	queue, exists := h.channelQueues[channel]
	if !exists {
		queue = &responseQueue{wake: make(chan struct{}, 1)}
		h.channelQueues[channel] = queue
		h.workers.Add(1)
		go h.dispatchChannel(ctx, queue)
	}
	queue.items = append(queue.items, response)
	h.dispatchMu.Unlock()
	select {
	case queue.wake <- struct{}{}:
	default:
	}
}

func (h *MessageHandler) dispatchChannel(ctx context.Context, queue *responseQueue) {
	defer h.workers.Done()
	for {
		h.dispatchMu.Lock()
		var response *Response
		if len(queue.items) > 0 {
			response = queue.items[0]
			queue.items[0] = nil
			queue.items = queue.items[1:]
		}
		h.dispatchMu.Unlock()
		if response == nil {
			select {
			case <-ctx.Done():
				return
			case <-queue.wake:
				continue
			}
		}
		select {
		case h.sendSlots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		func() {
			defer func() { <-h.sendSlots }()
			defer func() {
				if recovered := recover(); recovered != nil {
					stdlog.Printf("message send panic: %v", recovered)
				}
			}()
			h.SendMessage(ctx, response)
		}()
	}
}

func (h *MessageHandler) SendMessage(ctx context.Context, r *Response) {
	if h.sendOverride != nil {
		h.sendOverride(r)
		return
	}
	if r.Message == "" {
		return
	}

	start := time.Now()
	err := h.sendWithRetry(ctx, r)
	stdlog.Printf("[msg] type=%s channel=%s user=%s len=%d dur=%s err=%v", r.Type, r.ReplyChannelId, r.UserId, len(r.Message), time.Since(start), err)
}

func (h *MessageHandler) sendWithRetry(ctx context.Context, r *Response) error {
	const maxAttempts = 3
	backoff := 200 * time.Millisecond
	var err error
	if h.Adapter == nil {
		return fmt.Errorf("cannot send response: adapter is not configured")
	}
	r.AdapterID = h.Adapter.ID()

	attempts := maxAttempts
	if r.Type == "shutdown" {
		// The adapter can perform part of a shutdown reply before returning an
		// error. Retrying could then deliver duplicate notifications.
		attempts = 1
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		err = h.Adapter.Send(ctx, *r)
		if err == nil {
			if r.Type == "shutdown" {
				marker, _ := json.Marshal(map[string]string{
					"user":    r.UserId,
					"channel": r.ReplyChannelId,
				})
				h.Cache.Put("sys_restarted_by_user", marker)
				if r.Shutdown != nil {
					r.Shutdown()
				}
			}
			return nil
		}
		if attempt < attempts {
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			backoff *= 2
		}
	}
	log.Error(err)
	return err
}
