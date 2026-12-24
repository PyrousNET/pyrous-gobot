package mattermost

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"context"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/pyrousnet/pyrous-gobot/internal/mmclient"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

func TestSendCommandPreservesDirectMessageCommandBehavior(t *testing.T) {
	var commandArgs model.CommandArgs
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/channels/direct":
			_, _ = w.Write([]byte(`{"id":"dm-channel"}`))
		case "/api/v4/commands/execute":
			if err := json.NewDecoder(r.Body).Decode(&commandArgs); err != nil {
				t.Errorf("decode command args: %v", err)
			}
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := &mmclient.MMClient{
		Client:  model.NewAPIv4Client(server.URL),
		BotUser: &model.User{Id: "bot-id"},
		BotTeam: &model.Team{Id: "team-id"},
	}
	adapter := New(client)
	tests := []struct {
		name        string
		channelID   string
		message     string
		wantTeamID  string
		wantCommand string
	}{
		{name: "direct message", channelID: "dm-channel", message: "hello", wantTeamID: "team-id", wantCommand: "/echo hello"},
		{name: "quoted slash command in direct message", channelID: "dm-channel", message: `/echo "hello from ben"`, wantTeamID: "team-id", wantCommand: "hello from ben"},
		{name: "public channel", channelID: "public-channel", message: "hello", wantCommand: "/echo hello"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandArgs = model.CommandArgs{}
			if err := adapter.Send(context.Background(), platform.Response{
				Type: "command", ReplyChannelId: tt.channelID, UserId: "user-id", Message: tt.message,
			}); err != nil {
				t.Fatalf("Send() error = %v", err)
			}
			if commandArgs.ChannelId != tt.channelID || commandArgs.TeamId != tt.wantTeamID || commandArgs.Command != tt.wantCommand {
				t.Fatalf("command args = %#v", commandArgs)
			}
		})
	}
}

func TestMessageFromEventNormalizesMattermostPost(t *testing.T) {
	client := &mmclient.MMClient{BotUser: &model.User{Id: "bot-id"}}
	adapter := New(client)
	post := &model.Post{
		Id:        "post-id",
		ChannelId: "channel-id",
		UserId:    "user-id",
		RootId:    "thread-id",
		Message:   "!help",
	}
	encoded, err := json.Marshal(post)
	if err != nil {
		t.Fatal(err)
	}
	event := model.NewWebSocketEvent(model.WebsocketEventPosted, "", "channel-id", "", nil, "")
	event.Add("post", string(encoded))
	event.Add("sender_name", "@ben")

	message, ok := adapter.messageFromEvent(event)
	if !ok {
		t.Fatal("messageFromEvent() did not accept posted event")
	}
	if message.AdapterID != "mattermost" || message.ID != "post-id" || message.Text != "!help" || message.ReplyToID != "thread-id" {
		t.Fatalf("normalized event = %#v", message)
	}
	if message.Channel.ID != "channel-id" || message.User.ID != "user-id" || message.User.Username != "ben" || message.IsBot {
		t.Fatalf("normalized identities = %#v", message)
	}
}

func TestMessageFromEventMarksBotPosts(t *testing.T) {
	client := &mmclient.MMClient{BotUser: &model.User{Id: "bot-id"}}
	adapter := New(client)
	encoded, err := json.Marshal(&model.Post{UserId: "bot-id", ChannelId: "channel-id", Message: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	event := model.NewWebSocketEvent(model.WebsocketEventPosted, "", "channel-id", "", nil, "")
	event.Add("post", string(encoded))

	message, ok := adapter.messageFromEvent(event)
	if !ok || !message.IsBot {
		t.Fatalf("messageFromEvent() = %#v, %t; want bot post", message, ok)
	}
}

func TestEventWorkerPoolSubmitCanBeCancelledWhileFull(t *testing.T) {
	pool := newEventWorkerPool(1)
	release := make(chan struct{})
	if !pool.submit(context.Background(), func() { <-release }) {
		t.Fatal("first worker was not submitted")
	}

	ctx, cancel := context.WithCancel(context.Background())
	pingTimeout := make(chan bool, 1)
	go cancelOnPingTimeout(ctx, pingTimeout, cancel)
	started := time.Now()
	pingTimeout <- true
	if pool.submit(ctx, func() {}) {
		t.Fatal("worker submitted after cancellation while pool was full")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("cancelled submit took %s", elapsed)
	}
	close(release)
	pool.wait()
}
