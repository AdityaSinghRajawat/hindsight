package utils

import "sync"

// Cache is a small, thread-safe, fixed-capacity LRU cache keyed by string. It
// is the in-memory counterpart to an external cache (e.g. Redis): a value type
// with a constructor, injected wherever caching is needed rather than embedded
// in a consumer. Generics keep it type-safe and reusable across value types.
//
// Eviction is least-recently-used; there is no TTL because our use cases want a
// bounded working set, not time-based expiry.
type Cache[V any] struct {
	capacity int
	mutex    sync.Mutex
	order    []string
	entries  map[string]V
}

// NewCache builds an LRU cache holding at most capacity entries.
func NewCache[V any](capacity int) *Cache[V] {
	return &Cache[V]{
		capacity: capacity,
		entries:  make(map[string]V, capacity),
	}
}

// Get returns the cached value for key, marking it most-recently-used.
func (cache *Cache[V]) Get(key string) (V, bool) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()

	value, exists := cache.entries[key]
	if exists {
		cache.touch(key)
	}

	return value, exists
}

// Set stores value under key, evicting the least-recently-used entry when the
// cache is already at capacity.
func (cache *Cache[V]) Set(key string, value V) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()

	if _, exists := cache.entries[key]; exists {
		cache.entries[key] = value
		cache.touch(key)
		return
	}

	if len(cache.entries) >= cache.capacity && len(cache.order) > 0 {
		oldest := cache.order[0]
		cache.order = cache.order[1:]
		delete(cache.entries, oldest)
	}

	cache.entries[key] = value
	cache.order = append(cache.order, key)
}

// touch moves key to the most-recently-used end of the order list. Callers hold
// the mutex.
func (cache *Cache[V]) touch(key string) {
	for index, existing := range cache.order {
		if existing == key {
			cache.order = append(cache.order[:index], cache.order[index+1:]...)
			cache.order = append(cache.order, key)
			return
		}
	}
}
