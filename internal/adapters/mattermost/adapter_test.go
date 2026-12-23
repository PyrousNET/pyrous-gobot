package mattermost

import (
	"encoding/json"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/pyrousnet/pyrous-gobot/internal/mmclient"
)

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
