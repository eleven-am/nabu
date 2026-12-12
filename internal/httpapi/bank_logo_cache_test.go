package httpapi

import (
	"testing"
	"time"
)

var cacheStart = time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC)

func logoOfSize(size int) servedImage {
	return servedImage{bytes: make([]byte, size), contentType: "image/png", etag: "etag"}
}

func TestBankLogoCacheEvictsTheLeastRecentlyUsedLogoPastItsByteCap(t *testing.T) {
	cache := newBankLogoCache(10, time.Hour)
	first, second, third := bankLogoKey{"FR", "a"}, bankLogoKey{"FR", "b"}, bankLogoKey{"FR", "c"}
	cache.put(first, logoOfSize(4), cacheStart)
	cache.put(second, logoOfSize(4), cacheStart)
	if _, found := cache.get(first, cacheStart); !found {
		t.Fatal("first logo missing before the cap is reached")
	}

	cache.put(third, logoOfSize(4), cacheStart)

	if _, found := cache.get(second, cacheStart); found {
		t.Error("the least recently used logo survived past the byte cap")
	}
	for _, key := range []bankLogoKey{first, third} {
		if _, found := cache.get(key, cacheStart); !found {
			t.Errorf("%v was evicted, want it kept", key)
		}
	}
}

func TestBankLogoCacheForgetsALogoAfterItsLifetime(t *testing.T) {
	cache := newBankLogoCache(10, time.Hour)
	key := bankLogoKey{"FR", "a"}
	cache.put(key, logoOfSize(4), cacheStart)

	if _, found := cache.get(key, cacheStart.Add(time.Hour-time.Second)); !found {
		t.Fatal("logo missing inside its lifetime")
	}
	if _, found := cache.get(key, cacheStart.Add(time.Hour)); found {
		t.Fatal("logo served after its lifetime")
	}
}

func TestBankLogoCacheKeepsNothingLargerThanItsCap(t *testing.T) {
	cache := newBankLogoCache(10, time.Hour)
	kept := bankLogoKey{"FR", "a"}
	cache.put(kept, logoOfSize(4), cacheStart)

	cache.put(bankLogoKey{"FR", "huge"}, logoOfSize(11), cacheStart)

	if _, found := cache.get(bankLogoKey{"FR", "huge"}, cacheStart); found {
		t.Error("a logo larger than the cap was kept")
	}
	if _, found := cache.get(kept, cacheStart); !found {
		t.Error("an oversized logo evicted a logo that fit")
	}
}
