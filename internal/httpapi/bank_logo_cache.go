package httpapi

import (
	"container/list"
	"sync"
	"time"
)

type bankLogoKey struct {
	country string
	name    string
}

type cachedBankLogo struct {
	key        bankLogoKey
	image      servedImage
	freshUntil time.Time
}

type bankLogoCache struct {
	capacityBytes int
	lifetime      time.Duration

	mu        sync.Mutex
	usedBytes int
	recency   *list.List
	entries   map[bankLogoKey]*list.Element
}

func newBankLogoCache(capacityBytes int, lifetime time.Duration) *bankLogoCache {
	return &bankLogoCache{
		capacityBytes: capacityBytes,
		lifetime:      lifetime,
		recency:       list.New(),
		entries:       map[bankLogoKey]*list.Element{},
	}
}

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

func (c *bankLogoCache) remove(element *list.Element) {
	cached := c.recency.Remove(element).(cachedBankLogo)
	delete(c.entries, cached.key)
	c.usedBytes -= len(cached.image.bytes)
}
