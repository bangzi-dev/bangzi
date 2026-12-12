package checker

import (
	"testing"
	"time"
)

// The cache is bounded: remembering beyond the limit evicts the oldest
// entry instead of growing for the life of the process.
func TestRDAPCacheEvictsOldestAtLimit(t *testing.T) {
	c := newRDAPClient("http://unused.invalid")
	c.maxEntries = 2

	base := time.Now()
	c.remember("a.example.com", rdapEntry{at: base})
	c.remember("b.example.com", rdapEntry{at: base.Add(time.Minute)})
	c.remember("c.example.com", rdapEntry{at: base.Add(2 * time.Minute)})

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) != 2 {
		t.Fatalf("cache size = %d, want the bound of 2", len(c.cache))
	}
	if _, ok := c.cache["a.example.com"]; ok {
		t.Fatal("oldest entry survived eviction")
	}
	if _, ok := c.cache["b.example.com"]; !ok {
		t.Fatal("newer entry was evicted instead of the oldest")
	}
	if _, ok := c.cache["c.example.com"]; !ok {
		t.Fatal("just-remembered entry is missing")
	}
}

// Refreshing an existing hostname at the bound must not evict anything:
// the entry is updated in place.
func TestRDAPCacheUpdateAtLimitDoesNotEvict(t *testing.T) {
	c := newRDAPClient("http://unused.invalid")
	c.maxEntries = 1

	base := time.Now()
	c.remember("a.example.com", rdapEntry{at: base})
	c.remember("a.example.com", rdapEntry{failed: true, at: base.Add(time.Minute)})

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) != 1 {
		t.Fatalf("cache size = %d, want 1", len(c.cache))
	}
	if got := c.cache["a.example.com"]; !got.failed {
		t.Fatalf("update did not replace the entry: %+v", got)
	}
}

// Clients built as struct literals (maxEntries unset) still get the bound.
func TestRDAPCacheZeroLimitFallsBackToBound(t *testing.T) {
	c := newRDAPClient("http://unused.invalid")
	c.maxEntries = 0

	base := time.Now()
	for i := 0; i < rdapMaxCacheEntries+1; i++ {
		name := "host" + string(rune('a'+i%26)) + string(rune('0'+i/26)) + ".example.com"
		c.remember(name, rdapEntry{at: base.Add(time.Duration(i) * time.Second)})
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) != rdapMaxCacheEntries {
		t.Fatalf("cache size = %d, want the fallback bound %d", len(c.cache), rdapMaxCacheEntries)
	}
}
