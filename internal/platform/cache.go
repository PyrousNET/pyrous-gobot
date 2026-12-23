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
	legacy bool
}

func NewScopedCache(base cache.Cache, adapterID string) *ScopedCache {
	return &ScopedCache{base: base, prefix: "platform:" + adapterID + ":", legacy: adapterID == "mattermost"}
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
	value, ok, err := c.base.Get(c.key(key))
	if ok || err != nil || !c.legacy {
		return value, ok, err
	}
	return c.base.Get(key)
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
	if c.legacy {
		for _, key := range keys {
			if _, ok := result[key]; ok {
				continue
			}
			if value, ok, _ := c.base.Get(key); ok {
				result[key] = value
			}
		}
	}
	return result
}

func (c *ScopedCache) Clean(key string) {
	c.base.Clean(c.key(key))
	if c.legacy {
		c.base.Clean(key)
	}
}

func (c *ScopedCache) GetKeys(prefix string) ([]string, error) {
	keys, err := c.base.GetKeys(c.key(prefix))
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(keys))
	for i, key := range keys {
		keys[i] = strings.TrimPrefix(key, c.prefix)
		seen[keys[i]] = struct{}{}
	}
	if c.legacy {
		legacyKeys, err := c.base.GetKeys(prefix)
		if err != nil {
			return keys, err
		}
		for _, key := range legacyKeys {
			if strings.HasPrefix(key, "platform:") {
				continue
			}
			if _, ok := seen[key]; !ok {
				keys = append(keys, key)
				seen[key] = struct{}{}
			}
		}
	}
	return keys, nil
}

func (c *ScopedCache) CleanAll() {
	keys, err := c.base.GetKeys(c.prefix)
	if err != nil {
		return
	}
	for _, key := range keys {
		c.base.Clean(key)
	}
	if c.legacy {
		keys, err = c.base.GetKeys("")
		if err != nil {
			return
		}
		for _, key := range keys {
			if !strings.HasPrefix(key, "platform:") {
				c.base.Clean(key)
			}
		}
	}
}

// Expire forwards TTL updates where the backing cache supports them.
func (c *ScopedCache) Expire(key string, ttl time.Duration) {
	if expirer, ok := c.base.(interface{ Expire(string, time.Duration) }); ok {
		expirer.Expire(c.key(key), ttl)
	}
}
