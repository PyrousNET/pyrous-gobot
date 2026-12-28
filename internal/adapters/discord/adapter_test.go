package discord

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

func TestNewRequiresTokenAndRequestsOnlyRequiredIntents(t *testing.T) {
	if _, err := New("  ", "", ""); err == nil {
		t.Fatal("New() accepted an empty token")
	}

	adapter, err := New("test-token", "https://settings.example", "debug-channel")
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	want := discordgo.IntentsGuilds | discordgo.IntentGuildMessages | discordgo.IntentDirectMessages | discordgo.IntentMessageContent
	if got := adapter.session.Identify.Intents; got != want {
		t.Fatalf("intents = %v, want %v", got, want)
	}
	if adapter.session.Token != "Bot test-token" {
		t.Fatalf("session token = %q, want Bot-prefixed token", adapter.session.Token)
	}
}

func TestMessageFromEventNormalizesDiscordMessage(t *testing.T) {
	adapter, err := New("test-token", "", "")
	if err != nil {
		t.Fatal(err)
	}
	adapter.session.State = discordgo.NewState()
	if err := adapter.session.State.GuildAdd(&discordgo.Guild{ID: "guild-id", Channels: []*discordgo.Channel{{ID: "channel-id", GuildID: "guild-id", Name: "general"}}}); err != nil {
		t.Fatalf("add test guild to Discord state: %v", err)
	}
	event := &discordgo.MessageCreate{Message: &discordgo.Message{
		ID: "message-id", ChannelID: "channel-id", GuildID: "guild-id", Content: "!help",
		Author:           &discordgo.User{ID: "user-id", Username: "someone"},
		MessageReference: &discordgo.MessageReference{MessageID: "parent-id"},
	}}

	message, ok := adapter.messageFromEvent(event)
	if !ok {
		t.Fatal("messageFromEvent() rejected a valid message")
	}
	if message.AdapterID != adapterID || message.ID != "message-id" || message.Text != "!help" || message.ReplyToID != "parent-id" {
		t.Fatalf("normalized message = %#v", message)
	}
	if message.Channel != (platform.Channel{ID: "channel-id", Name: "general"}) || message.User != (platform.User{ID: "user-id", Username: "someone"}) || message.IsDirect {
		t.Fatalf("normalized identities = %#v", message)
	}
}

func TestCommandText(t *testing.T) {
	tests := []struct{ input, want string }{
		{input: `/echo "hello from Discord" 5`, want: "hello from Discord"},
		{input: "/echo hello", want: "hello"},
		{input: "/echo", want: ""},
		{input: "/me waves", want: "*waves*"},
		{input: "plain response", want: "plain response"},
	}
	for _, tt := range tests {
		if got := commandText(tt.input); got != tt.want {
			t.Errorf("commandText(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestSplitMessagePreservesUnicodeAndLimit(t *testing.T) {
	got := splitMessage(strings.Repeat("🙂", 5), 2)
	if len(got) != 3 || got[0] != "🙂🙂" || got[1] != "🙂🙂" || got[2] != "🙂" {
		t.Fatalf("splitMessage() = %#v", got)
	}
}

func TestSendDirectMessageCreatesDMAndDisablesMentions(t *testing.T) {
	adapter, err := New("test-token", "", "")
	if err != nil {
		t.Fatal(err)
	}
	var sentPath string
	var sentBody string
	adapter.session.Client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, readErr := io.ReadAll(req.Body)
		if readErr != nil {
			return nil, readErr
		}
		sentPath = req.URL.Path
		sentBody = string(body)
		responseBody := `{"id":"dm-channel"}`
		if strings.HasSuffix(req.URL.Path, "/messages") {
			responseBody = `{"id":"message-id","channel_id":"dm-channel"}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(responseBody)), Request: req}, nil
	})}

	if err := adapter.sendDirectMessage(context.Background(), "user-id", "hello @everyone"); err != nil {
		t.Fatalf("sendDirectMessage() error = %v", err)
	}
	if sentPath != "/api/v9/channels/dm-channel/messages" {
		t.Fatalf("last request path = %q", sentPath)
	}
	if !strings.Contains(sentBody, `"parse":[]`) || !strings.Contains(sentBody, `hello @everyone`) {
		t.Fatalf("message body = %s; want mention parsing disabled", sentBody)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
