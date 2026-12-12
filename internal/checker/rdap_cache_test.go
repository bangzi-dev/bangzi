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
