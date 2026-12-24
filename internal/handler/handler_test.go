package handler

import (
	"context"
	"sync"
	"testing"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
	"github.com/pyrousnet/pyrous-gobot/internal/settings"
)

func TestHandleMessageIgnoresBotMessages(t *testing.T) {
	adapter := &handlerTestAdapter{id: "test", debug: platform.Channel{ID: "debug"}}
	h := &Handler{
		Adapter:  adapter,
		Settings: settings.SetupMockSettings(sync.RWMutex{}, settings.CommandSettings{CommandTrigger: "!", GameTrigger: "$"}),
		Cache:    &cache.MockCache{},
	}
	if err := h.HandleMessage(context.Background(), platform.Message{IsBot: true, Text: "!help"}); err != nil {
		t.Fatal(err)
	}
	if len(adapter.sent) != 0 {
		t.Fatalf("sent %d messages for a bot event, want none", len(adapter.sent))
	}
}

func TestHandleMessageAnswersDebugCheck(t *testing.T) {
	adapter := &handlerTestAdapter{id: "test", debug: platform.Channel{ID: "debug"}}
	h := &Handler{Adapter: adapter}
	err := h.HandleMessage(context.Background(), platform.Message{Channel: platform.Channel{ID: "debug"}, Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if len(adapter.sent) != 1 || adapter.sent[0].Message != "Yes I'm running" {
		t.Fatalf("debug response = %#v", adapter.sent)
	}
}

type handlerTestAdapter struct {
	id       string
	debug    platform.Channel
	sent     []platform.Response
	channels map[string]platform.Channel
}

func (a *handlerTestAdapter) ID() string                                  { return a.id }
func (a *handlerTestAdapter) Run(context.Context, platform.Handler) error { return nil }
func (a *handlerTestAdapter) Send(_ context.Context, response platform.Response) error {
	a.sent = append(a.sent, response)
	return nil
}
func (a *handlerTestAdapter) ResolveChannel(_ context.Context, name string) (platform.Channel, error) {
	if channel, ok := a.channels[name]; ok {
		return channel, nil
	}
	return platform.Channel{ID: name, Name: name}, nil
}
func (a *handlerTestAdapter) BotUser() platform.User {
	return platform.User{ID: "bot", Username: "bennder"}
}
func (a *handlerTestAdapter) DebugChannel() platform.Channel                     { return a.debug }
func (a *handlerTestAdapter) ListUsers(context.Context) ([]platform.User, error) { return nil, nil }
func (a *handlerTestAdapter) SettingsURL() string                                { return "" }
func (a *handlerTestAdapter) KeepAlive(context.Context) error                    { return nil }
