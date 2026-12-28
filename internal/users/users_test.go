package users

import (
	"testing"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
	"github.com/pyrousnet/pyrous-gobot/internal/platform"
)

func TestHandleMessageRegistersUnknownUserAndPreservesExistingFields(t *testing.T) {
	c := platform.NewScopedCache(cache.GetLocalCache(), "discord")
	if err := HandleMessage(platform.Message{User: platform.User{ID: "discord-id", Username: "ben"}, Text: "!help"}, c); err != nil {
		t.Fatalf("HandleMessage() error = %v", err)
	}
	user, ok, err := GetUser("ben", c)
	if err != nil || !ok {
		t.Fatalf("GetUser() = %#v, %t, %v", user, ok, err)
	}
	if user.Id != "discord-id" || user.Name != "ben" || user.Message != "!help" {
		t.Fatalf("new user = %#v", user)
	}

	user.SyndFeed = "feed"
	user.FeedCount = 3
	UpdateUser(user, c)
	if err := HandleMessage(platform.Message{User: platform.User{ID: "discord-id", Username: "ben"}, Text: "next"}, c); err != nil {
		t.Fatalf("HandleMessage() error = %v", err)
	}
	user, _, err = GetUser("ben", c)
	if err != nil {
		t.Fatal(err)
	}
	if user.Message != "next" || user.SyndFeed != "feed" || user.FeedCount != 3 {
		t.Fatalf("updated user = %#v", user)
	}
}
