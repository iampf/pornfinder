// Package cache = bounded in-memory TTL cache (go-cache) with a max-items cap
// (oldest-inserted entries are evicted first when the cap is exceeded).
package cache

import (
	"sync"
	"time"

	"github.com/patrickmn/go-cache"
)

type TTL struct {
	c     *cache.Cache
	max   int
	mu    sync.RWMutex
	order []string
}

func New(ttl time.Duration, maxItems int) *TTL {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if maxItems <= 0 {
		maxItems = 5000
	}
	return &TTL{c: cache.New(ttl, ttl*2), max: maxItems}
}

func (t *TTL) Get(key string) (interface{}, bool) { return t.c.Get(key) }

func (t *TTL) Set(key string, val interface{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.c.Set(key, val, 0)
	t.order = append(t.order, key)
	if len(t.order) > t.max {
		overflow := t.order[:len(t.order)-t.max]
		t.order = t.order[len(t.order)-t.max:]
		for _, k := range overflow {
			t.c.Delete(k)
		}
	}
}

// Clear flushes every entry (used after new videos are written).
func (t *TTL) Clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.c.Flush()
	t.order = nil
}

func (t *TTL) Len() int { return t.c.ItemCount() }

func (t *TTL) DeleteExpired() { t.c.DeleteExpired() }
