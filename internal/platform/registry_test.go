package platform

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type testAdapter struct{ id string }

func (a testAdapter) ID() string                         { return a.id }
func (testAdapter) Run(context.Context, Handler) error   { return nil }
func (testAdapter) Send(context.Context, Response) error { return nil }
func (testAdapter) ResolveChannel(context.Context, string) (Channel, error) {
	return Channel{}, nil
}
func (testAdapter) BotUser() User                             { return User{} }
func (testAdapter) DebugChannel() Channel                     { return Channel{} }
func (testAdapter) ListUsers(context.Context) ([]User, error) { return nil, nil }
func (testAdapter) SettingsURL() string                       { return "" }
func (testAdapter) KeepAlive(context.Context) error           { return nil }

func TestNewRegistryKeepsAdaptersByID(t *testing.T) {
	mattermost := testAdapter{id: "mattermost"}
	discord := testAdapter{id: "discord"}
	registry, err := NewRegistry(mattermost, discord)
	if err != nil {
		t.Fatal(err)
	}

	if got, ok := registry.Get("mattermost"); !ok || got.ID() != "mattermost" {
		t.Fatalf("Get(mattermost) = (%v, %t), want registered adapter", got, ok)
	}
	if got, ok := registry.Get("discord"); !ok || got.ID() != "discord" {
		t.Fatalf("Get(discord) = (%v, %t), want registered adapter", got, ok)
	}
	if got := registry.Adapters(); len(got) != 2 {
		t.Fatalf("Adapters() has %d entries, want 2", len(got))
	}
}

func TestNewRegistryRejectsInvalidOrDuplicateIDs(t *testing.T) {
	tests := []struct {
		name     string
		adapters []Adapter
	}{
		{name: "nil adapter", adapters: []Adapter{nil}},
		{name: "empty ID", adapters: []Adapter{testAdapter{}}},
		{name: "whitespace ID", adapters: []Adapter{testAdapter{id: " chat "}}},
		{name: "namespace delimiter ID", adapters: []Adapter{testAdapter{id: "chat:discord"}}},
		{name: "glob wildcard ID", adapters: []Adapter{testAdapter{id: "chat*"}}},
		{name: "duplicate ID", adapters: []Adapter{testAdapter{id: "chat"}, testAdapter{id: "chat"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewRegistry(tt.adapters...); err == nil {
				t.Fatal("NewRegistry() error = nil, want validation error")
			}
		})
	}
}

func TestRegistrySendRoutesToNamedAdapter(t *testing.T) {
	var got Response
	wantErr := errors.New("send failed")
	adapter := &recordingAdapter{testAdapter: testAdapter{id: "discord"}, send: func(_ context.Context, response Response) error {
		got = response
		return wantErr
	}}
	registry, err := NewRegistry(adapter, testAdapter{id: "mattermost"})
	if err != nil {
		t.Fatal(err)
	}

	response := Response{AdapterID: "discord", ReplyChannelId: "channel-7", Message: "hello"}
	if err := registry.Send(context.Background(), response); !errors.Is(err, wantErr) {
		t.Fatalf("Send() error = %v, want %v", err, wantErr)
	}
	if !reflect.DeepEqual(got, response) {
		t.Fatalf("sent response = %#v, want %#v", got, response)
	}
}

func TestRegistryRunsEachAdapterWithItsHandler(t *testing.T) {
	events := make(chan string, 2)
	started := make(chan struct{}, 2)
	adapters := []Adapter{
		&runningAdapter{testAdapter: testAdapter{id: "one"}, started: started},
		&runningAdapter{testAdapter: testAdapter{id: "two"}, started: started},
	}
	registry, err := NewRegistry(adapters...)
	if err != nil {
		t.Fatal(err)
	}
	handlers := map[string]Handler{
		"one": func(_ context.Context, message Message) error { events <- message.AdapterID; return nil },
		"two": func(_ context.Context, message Message) error { events <- message.AdapterID; return nil },
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- registry.Run(ctx, handlers) }()

	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			cancel()
			t.Fatal("adapter did not start")
		}
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-events:
			seen[id] = true
		case <-time.After(time.Second):
			cancel()
			t.Fatal("adapter event was not routed")
		}
	}
	cancel()
	if err := <-result; err != nil {
		t.Fatalf("Registry.Run() error = %v", err)
	}
	if !seen["one"] || !seen["two"] {
		t.Fatalf("events routed to adapters = %v", seen)
	}
}

type recordingAdapter struct {
	testAdapter
	send func(context.Context, Response) error
}

func (a *recordingAdapter) Send(ctx context.Context, response Response) error {
	return a.send(ctx, response)
}

type runningAdapter struct {
	testAdapter
	started chan struct{}
}

func (a *runningAdapter) Run(ctx context.Context, handler Handler) error {
	a.started <- struct{}{}
	if err := handler(ctx, Message{AdapterID: a.id}); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}
