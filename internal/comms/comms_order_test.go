package comms

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

type failingShutdownAdapter struct {
	platform.Adapter
	attempts int
}

func TestMessageDispatcherStopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	handler := MessageHandler{ResponseCh: make(chan Response)}
	done := handler.StartMessageHandler(ctx)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("message dispatcher did not stop after context cancellation")
	}
}

type blockingChannelAdapter struct {
	platform.Adapter
	startedA chan struct{}
	releaseA chan struct{}
	sentB    chan struct{}
}

func (a *blockingChannelAdapter) ID() string { return "test" }
func (a *blockingChannelAdapter) Send(_ context.Context, response platform.Response) error {
	if response.ReplyChannelId == "channel-a" {
		close(a.startedA)
		<-a.releaseA
		return nil
	}
	if response.ReplyChannelId == "channel-b" {
		close(a.sentB)
	}
	return nil
}

func TestSlowChannelDoesNotBlockAnotherChannel(t *testing.T) {
	adapter := &blockingChannelAdapter{
		startedA: make(chan struct{}),
		releaseA: make(chan struct{}),
		sentB:    make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := MessageHandler{Adapter: adapter, ResponseCh: make(chan Response, 2)}
	done := handler.StartMessageHandler(ctx)
	handler.ResponseCh <- Response{ReplyChannelId: "channel-a", Type: "post", Message: "slow"}
	select {
	case <-adapter.startedA:
	case <-time.After(time.Second):
		t.Fatal("channel A send did not start")
	}
	handler.ResponseCh <- Response{ReplyChannelId: "channel-b", Type: "post", Message: "fast"}
	select {
	case <-adapter.sentB:
	case <-time.After(time.Second):
		t.Fatal("channel B was blocked by the channel A send")
	}
	close(adapter.releaseA)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("response dispatcher did not stop")
	}
}

func (a *failingShutdownAdapter) ID() string { return "test" }
func (a *failingShutdownAdapter) Send(context.Context, platform.Response) error {
	a.attempts++
	return errors.New("partial shutdown send failed")
}

func TestShutdownResponseIsNotRetriedAfterPartialFailure(t *testing.T) {
	adapter := &failingShutdownAdapter{}
	shutdownCalled := false
	handler := MessageHandler{Adapter: adapter, Cache: cache.GetLocalCache()}
	err := handler.sendWithRetry(context.Background(), &Response{
		Type: "shutdown", Message: "restart", Shutdown: func() { shutdownCalled = true },
	})
	if err == nil {
		t.Fatal("sendWithRetry() error = nil, want failure")
	}
	if adapter.attempts != 1 {
		t.Fatalf("shutdown send attempts = %d, want 1", adapter.attempts)
	}
	if shutdownCalled {
		t.Fatal("shutdown cancellation ran after failed send")
	}
}

func TestMessageOrderingTableDriven(t *testing.T) {
	tests := []struct {
		name   string
		msgs   []Response
		expect map[string][]uint64
	}{
		{
			name: "single channel out of order",
			msgs: []Response{
				{ReplyChannelId: "chan", Seq: 3},
				{ReplyChannelId: "chan", Seq: 1},
				{ReplyChannelId: "chan", Seq: 2},
			},
			expect: map[string][]uint64{"chan": {1, 2, 3}},
		},
		{
			name: "multiple channels interleaved",
			msgs: []Response{
				{ReplyChannelId: "chan1", Seq: 2},
				{ReplyChannelId: "chan2", Seq: 1},
				{ReplyChannelId: "chan1", Seq: 1},
				{ReplyChannelId: "chan2", Seq: 2},
			},
			expect: map[string][]uint64{
				"chan1": {1, 2},
				"chan2": {1, 2},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := MessageHandler{
				ResponseCh: make(chan Response, len(tt.msgs)),
			}

			got := make(chan Response, len(tt.msgs))
			h.sendOverride = func(r *Response) {
				got <- *r
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := h.StartMessageHandler(ctx)

			for i := range tt.msgs {
				h.ResponseCh <- tt.msgs[i]
			}

			wantCount := 0
			for _, want := range tt.expect {
				wantCount += len(want)
			}
			gotByChannel := make(map[string][]uint64)
			for range wantCount {
				select {
				case response := <-got:
					gotByChannel[response.ReplyChannelId] = append(gotByChannel[response.ReplyChannelId], response.Seq)
				case <-time.After(time.Second):
					cancel()
					t.Fatal("timed out waiting for ordered replies")
				}
			}
			cancel()
			<-done
			for ch, want := range tt.expect {
				seqs := gotByChannel[ch]
				if !reflect.DeepEqual(seqs, want) {
					t.Fatalf("channel %s sequence = %v, want %v", ch, seqs, want)
				}
			}
		})
	}
}
