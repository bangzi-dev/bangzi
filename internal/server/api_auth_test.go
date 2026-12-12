package server

import (
	"sync"
	"testing"

	"github.com/bangzi-dev/bangzi/internal/auth"
)

// The dummy hash is computed lazily on first use (sync.OnceValue) so packet
// init never pays the argon2id working set. Every caller must observe the
// same value, including under concurrent first use.
func TestDummyHashIsStableUnderConcurrency(t *testing.T) {
	const callers = 16
	results := make([]string, callers)

	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = dummyHash()
		}(i)
	}
	wg.Wait()

	first := results[0]
	if first == "" {
		t.Fatal("dummyHash() is empty")
	}
	for i, h := range results[1:] {
		if h != first {
			t.Fatalf("caller %d got a different dummy hash", i+1)
		}
	}

	ok, err := auth.VerifyPassword("definitely-not-the-password", first)
	if err != nil {
		t.Fatalf("VerifyPassword against dummy hash: %v", err)
	}
	if ok {
		t.Fatal("an arbitrary password verified against the dummy hash")
	}
}
