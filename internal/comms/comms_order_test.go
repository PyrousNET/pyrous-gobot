package comms

import (
	"context"
	"errors"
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
				expected:   make(map[string]uint64),
				pending:    make(map[string]map[uint64]*Response),
				nextSeq:    make(map[string]uint64),
			}

			got := make(map[string][]uint64)
			h.sendOverride = func(r *Response) {
				got[r.ReplyChannelId] = append(got[r.ReplyChannelId], r.Seq)
			}

			for i := range tt.msgs {
				h.enqueueAndSend(context.Background(), &tt.msgs[i])
			}

			for ch, want := range tt.expect {
				seqs := got[ch]
				if len(seqs) != len(want) {
					t.Fatalf("channel %s expected %d messages, got %d", ch, len(want), len(seqs))
				}
				for i := range want {
					if seqs[i] != want[i] {
						t.Fatalf("channel %s at %d expected %d, got %d", ch, i, want[i], seqs[i])
					}
				}
			}
		})
	}
}
