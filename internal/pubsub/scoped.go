package pubsub

import "github.com/go-redis/redis/v8"

// Scoped wraps Redis channels and keys so independent adapters can share one
// pubsub connection without consuming each other's scheduled work.
type Scoped struct {
	base   Pubsub
	prefix string
}

func NewScoped(base Pubsub, adapterID string) *Scoped {
	if adapterID == "mattermost" {
		// Keep existing Mattermost reminder keys and subscriptions readable.
		return &Scoped{base: base}
	}
	return &Scoped{base: base, prefix: "platform:" + adapterID + ":"}
}

func (s *Scoped) Publish(channel, payload string) error {
	return s.base.Publish(s.prefix+channel, payload)
}

func (s *Scoped) Subscribe(channel string) *redis.PubSub {
	return s.base.Subscribe(s.prefix + channel)
}

func (s *Scoped) Get(key string) *redis.StringCmd { return s.base.Get(s.prefix + key) }
func (s *Scoped) Del(key string) *redis.IntCmd    { return s.base.Del(s.prefix + key) }
func (s *Scoped) Set(key string, value []byte) *redis.StatusCmd {
	return s.base.Set(s.prefix+key, value)
}

func (s *Scoped) Close() error { return nil }
