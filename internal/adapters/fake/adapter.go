// Package fake provides an in-memory platform adapter for integration tests
// and local adapter development.
package fake

import (
	"context"
	"fmt"
	"sync"

	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

type Adapter struct {
	id       string
	users    []platform.User
	channels map[string]platform.Channel
	debug    platform.Channel
	incoming []platform.Message
	sent     chan platform.Response
	mu       sync.Mutex
}

func New(id string, users []platform.User, incoming []platform.Message) *Adapter {
	return &Adapter{
		id:       id,
		users:    append([]platform.User(nil), users...),
		incoming: append([]platform.Message(nil), incoming...),
		channels: make(map[string]platform.Channel),
		sent:     make(chan platform.Response, 32),
	}
}

func (a *Adapter) ID() string { return a.id }

func (a *Adapter) Run(ctx context.Context, handler platform.Handler) error {
	for _, message := range a.incoming {
		if message.AdapterID == "" {
			message.AdapterID = a.id
		}
		if message.AdapterID != a.id {
			return fmt.Errorf("fake adapter %q received message tagged for %q", a.id, message.AdapterID)
		}
		if err := handler(ctx, message); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return ctx.Err()
}

func (a *Adapter) Send(ctx context.Context, response platform.Response) error {
	select {
	case a.sent <- response:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *Adapter) Sent() <-chan platform.Response { return a.sent }

func (a *Adapter) ResolveChannel(_ context.Context, name string) (platform.Channel, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if channel, ok := a.channels[name]; ok {
		return channel, nil
	}
	channel := platform.Channel{ID: name, Name: name}
	a.channels[name] = channel
	return channel, nil
}

func (a *Adapter) BotUser() platform.User         { return platform.User{ID: "fake-bot", Username: "fakebot"} }
func (a *Adapter) DebugChannel() platform.Channel { return a.debug }
func (a *Adapter) ListUsers(context.Context) ([]platform.User, error) {
	return append([]platform.User(nil), a.users...), nil
}
func (a *Adapter) SettingsURL() string             { return "" }
func (a *Adapter) KeepAlive(context.Context) error { return nil }
