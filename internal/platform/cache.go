package platform

import (
	"strings"
	"time"

	"github.com/pyrousnet/pyrous-gobot/internal/cache"
)

// ScopedCache keeps per-platform users and games from colliding when adapters
// share a backing cache.
type ScopedCache struct {
	base   cache.Cache
	prefix string
}

func NewScopedCache(base cache.Cache, adapterID string) *ScopedCache {
	if adapterID == "mattermost" {
		// Preserve existing Mattermost keys so old values and TTLs keep their
		// original meaning and cannot reappear as a fallback after expiration.
		return &ScopedCache{base: base}
	}
	return &ScopedCache{base: base, prefix: "platform:" + adapterID + ":"}
}

func (c *ScopedCache) key(key string) string { return c.prefix + key }

func (c *ScopedCache) Put(key string, value interface{}) { c.base.Put(c.key(key), value) }

func (c *ScopedCache) PutAll(values map[string]interface{}) {
	scoped := make(map[string]interface{}, len(values))
	for key, value := range values {
		scoped[c.key(key)] = value
	}
	c.base.PutAll(scoped)
}

func (c *ScopedCache) Get(key string) (interface{}, bool, error) {
	return c.base.Get(c.key(key))
}

func (c *ScopedCache) GetAll(keys []string) map[string]interface{} {
	scoped := make([]string, len(keys))
	for i, key := range keys {
		scoped[i] = c.key(key)
	}
	values := c.base.GetAll(scoped)
	result := make(map[string]interface{}, len(values))
	for key, value := range values {
		result[strings.TrimPrefix(key, c.prefix)] = value
	}
	return result
}

func (c *ScopedCache) Clean(key string) {
	c.base.Clean(c.key(key))
}

func (c *ScopedCache) GetKeys(prefix string) ([]string, error) {
	keys, err := c.base.GetKeys(c.key(prefix))
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		if c.prefix != "" && !strings.HasPrefix(key, c.prefix) {
			continue
		}
		if c.prefix == "" && strings.HasPrefix(key, "platform:") {
			continue
		}
		result = append(result, strings.TrimPrefix(key, c.prefix))
	}
	return result, nil
}

func (c *ScopedCache) CleanAll() {
	keys, err := c.base.GetKeys(c.prefix)
	if err != nil {
		return
	}
	for _, key := range keys {
		inScope := c.prefix != "" && strings.HasPrefix(key, c.prefix)
		isLegacyMattermostKey := c.prefix == "" && !strings.HasPrefix(key, "platform:")
		if inScope || isLegacyMattermostKey {
			c.base.Clean(key)
		}
	}
}

// Expire forwards TTL updates where the backing cache supports them.
func (c *ScopedCache) Expire(key string, ttl time.Duration) {
	if expirer, ok := c.base.(interface{ Expire(string, time.Duration) }); ok {
		expirer.Expire(c.key(key), ttl)
	}
}
