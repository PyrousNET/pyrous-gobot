package handler

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/comms"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
	"github.com/pyrousnet/pyrous-gobot/internal/settings"
)

func TestHandleCommand_HelpCommandResponds(t *testing.T) {
	const channelID = "chan123"
	h := &Handler{
		Adapter:         &handlerTestAdapter{id: "test"},
		Settings:        settings.SetupMockSettings(sync.RWMutex{}, settings.CommandSettings{CommandTrigger: "!", GameTrigger: "$"}),
		Cache:           &cache.MockCache{},
		ResponseChannel: make(chan comms.Response, 1),
	}
	message := platform.Message{
		Channel: platform.Channel{ID: channelID},
		User:    platform.User{ID: "user1", Username: "tester"},
		Text:    "!help",
	}
	if err := h.HandleCommand(context.Background(), message); err != nil {
		t.Fatalf("HandleCommand error: %v", err)
	}
	response := <-h.ResponseChannel
	if response.ReplyChannelId != channelID {
		t.Fatalf("reply channel = %q, want %q", response.ReplyChannelId, channelID)
	}
	if !strings.Contains(response.Message, "Available commands") {
		t.Fatalf("unexpected help response: %q", response.Message)
	}
}
