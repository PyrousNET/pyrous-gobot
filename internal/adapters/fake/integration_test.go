package fake_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pyrousnet/pyrous-gobot/internal/adapters/fake"
	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/handler"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

func TestAdapterRegistryRoutesCommandAndReply(t *testing.T) {
	adapter := fake.New("fake", []platform.User{{ID: "user-1", Username: "ben"}}, []platform.Message{{
		ID:      "message-1",
		Channel: platform.Channel{ID: "channel-1", Name: "general"},
		User:    platform.User{ID: "user-1", Username: "ben"},
		Text:    "!help",
	}})
	registry, err := platform.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	botHandler, err := handler.NewHandler(ctx, adapter, platform.NewScopedCache(cache.GetLocalCache(), adapter.ID()), nil)
	if err != nil {
		t.Fatal(err)
	}
	runDone := make(chan error, 1)
	go func() {
		runDone <- registry.Run(ctx, map[string]platform.Handler{adapter.ID(): botHandler.HandleMessage})
	}()

	select {
	case response := <-adapter.Sent():
		if response.AdapterID != adapter.ID() {
			t.Fatalf("response adapter ID = %q, want %q", response.AdapterID, adapter.ID())
		}
		if response.UserId != "user-1" || response.Type != "dm" || !strings.Contains(response.Message, "Available commands") {
			t.Fatalf("unexpected help reply: %#v", response)
		}
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("timed out waiting for the adapter reply")
	}

	cancel()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("adapter registry returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("adapter registry did not stop after cancellation")
	}
}
