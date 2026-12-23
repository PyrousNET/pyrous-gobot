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

	// sendOverride is used in tests to bypass adapter calls.
	sendOverride func(*Response)
}

func (h *MessageHandler) StartMessageHandler() {
	h.expected = make(map[string]uint64)
	h.pending = make(map[string]map[uint64]*Response)
	h.nextSeq = make(map[string]uint64)
	go func() {
		for r := range h.ResponseCh {
			func(resp Response) {
				defer func() {
					if rec := recover(); rec != nil {
						stdlog.Printf("message handler panic: %v", rec)
					}
				}()
				h.enqueueAndSend(&resp)
			}(r)
		}
	}()
}

// enqueueAndSend sequences messages per channel and dispatches them in order.
func (h *MessageHandler) enqueueAndSend(r *Response) {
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
	for {
		resp, ok := h.pending[ch][next]
		if !ok {
			break
		}
		delete(h.pending[ch], next)
		h.expected[ch] = next + 1
		h.seqMu.Unlock()
		h.SendMessage(resp)
		h.seqMu.Lock()
		next = h.expected[ch]
	}
	h.seqMu.Unlock()
}

func (h *MessageHandler) SendMessage(r *Response) {
	if h.sendOverride != nil {
		h.sendOverride(r)
		return
	}
	if r.Message == "" {
		return
	}

	start := time.Now()
	err := h.sendWithRetry(r)
	stdlog.Printf("[msg] type=%s channel=%s user=%s len=%d dur=%s err=%v", r.Type, r.ReplyChannelId, r.UserId, len(r.Message), time.Since(start), err)
}

func (h *MessageHandler) sendWithRetry(r *Response) error {
	const maxAttempts = 3
	backoff := 200 * time.Millisecond
	var err error
	if h.Adapter == nil {
		return fmt.Errorf("cannot send response: adapter is not configured")
	}
	r.AdapterID = h.Adapter.ID()

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		err = h.Adapter.Send(context.Background(), *r)
		if err == nil {
			if r.Type == "shutdown" {
				marker, _ := json.Marshal(map[string]string{
					"user":    r.UserId,
					"channel": r.ReplyChannelId,
				})
				h.Cache.Put("sys_restarted_by_user", marker)
				if r.Quit != nil {
					r.Quit <- true
				}
			}
			return nil
		}
		if attempt < maxAttempts {
			time.Sleep(backoff)
			backoff *= 2
		}
	}
	log.Error(err)
	return err
}
