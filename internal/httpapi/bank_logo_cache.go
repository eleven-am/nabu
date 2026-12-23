package httpapi

import (
	"container/list"
	"sync"
	"time"
)

// bankLogoKey identifies a bank's logo by country and lower-cased bank name.
type bankLogoKey struct {
	country string
	name    string
}

// cachedBankLogo is a cached image with the time until which it is fresh.
type cachedBankLogo struct {
	key        bankLogoKey
	image      servedImage
	freshUntil time.Time
}

// bankLogoCache is an in-memory cache of bank logos bounded by total image
// bytes. When full it discards the least recently used logos; entries also expire
// after a fixed lifetime. It is safe for concurrent use.
type bankLogoCache struct {
	capacityBytes int
	lifetime      time.Duration

	mu        sync.Mutex
	usedBytes int
	recency   *list.List
	entries   map[bankLogoKey]*list.Element
}

// newBankLogoCache returns a cache holding at most capacityBytes of images, each fresh for lifetime.
func newBankLogoCache(capacityBytes int, lifetime time.Duration) *bankLogoCache {
	return &bankLogoCache{
		capacityBytes: capacityBytes,
		lifetime:      lifetime,
		recency:       list.New(),
		entries:       map[bankLogoKey]*list.Element{},
	}
}

// get returns the cached logo if present and still fresh at now, marking it most
// recently used; an expired entry is removed.
func (c *bankLogoCache) get(key bankLogoKey, now time.Time) (servedImage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, found := c.entries[key]
	if !found {
		return servedImage{}, false
	}
	cached := element.Value.(cachedBankLogo)
	if !now.Before(cached.freshUntil) {
		c.remove(element)
		return servedImage{}, false
	}
	c.recency.MoveToFront(element)
	return cached.image, true
}

// put stores a logo, replacing any entry for the key and evicting the least
// recently used logos to make room. An image larger than the whole cache is not stored.
func (c *bankLogoCache) put(key bankLogoKey, image servedImage, now time.Time) {
	size := len(image.bytes)
	if size > c.capacityBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, found := c.entries[key]; found {
		c.remove(element)
	}
	for c.usedBytes+size > c.capacityBytes {
		c.remove(c.recency.Back())
	}
	c.entries[key] = c.recency.PushFront(cachedBankLogo{key: key, image: image, freshUntil: now.Add(c.lifetime)})
	c.usedBytes += size
}

// remove deletes an entry and releases its bytes; the caller holds the lock.
func (c *bankLogoCache) remove(element *list.Element) {
	cached := c.recency.Remove(element).(cachedBankLogo)
	delete(c.entries, cached.key)
	c.usedBytes -= len(cached.image.bytes)
}
