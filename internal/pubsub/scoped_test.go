package pubsub

import (
	"context"
	"testing"

	"github.com/go-redis/redis/v8"
)

type pubsubSpy struct {
	publishedChannel  string
	subscribedChannel string
	key               string
}

func (s *pubsubSpy) Publish(channel, _ string) error { s.publishedChannel = channel; return nil }
func (s *pubsubSpy) Subscribe(channel string) *redis.PubSub {
	s.subscribedChannel = channel
	return nil
}
func (s *pubsubSpy) Get(key string) *redis.StringCmd {
	s.key = key
	return redis.NewStringCmd(context.Background())
}
func (s *pubsubSpy) Del(key string) *redis.IntCmd {
	s.key = key
	return redis.NewIntCmd(context.Background())
}
func (s *pubsubSpy) Set(key string, _ []byte) *redis.StatusCmd {
	s.key = key
	return redis.NewStatusCmd(context.Background())
}
func (*pubsubSpy) Close() error { return nil }

func TestScopedPubsubPrefixesChannelsAndKeys(t *testing.T) {
	base := &pubsubSpy{}
	scoped := NewScoped(base, "discord")
	if err := scoped.Publish("reminders", "item"); err != nil {
		t.Fatal(err)
	}
	if base.publishedChannel != "platform:discord:reminders" {
		t.Fatalf("published channel = %q", base.publishedChannel)
	}
	scoped.Subscribe("reminders")
	if base.subscribedChannel != "platform:discord:reminders" {
		t.Fatalf("subscribed channel = %q", base.subscribedChannel)
	}
	scoped.Get("reminder-1")
	if base.key != "platform:discord:reminder-1" {
		t.Fatalf("key = %q", base.key)
	}
}
