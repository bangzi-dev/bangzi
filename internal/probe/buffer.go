package probe

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// maxBufferedResults bounds the on-disk backlog so a probe that stays offline
// for a long time cannot fill its disk.
const maxBufferedResults = 100000

// Buffer is a durable queue of results waiting to reach the server. Results
// survive a restart, which is what lets a probe that was offline for hours
// backfill its history once it reconnects.
type Buffer struct {
	mu      sync.Mutex
	path    string
	pending []Result
}

// OpenBuffer loads any backlog from path and returns a ready buffer.
func OpenBuffer(path string) (*Buffer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create buffer directory: %w", err)
	}
	b := &Buffer{path: path}

	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return b, nil
		}
		return nil, fmt.Errorf("open result buffer: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var result Result
		if err := json.Unmarshal(line, &result); err != nil {
			// A partially written line is dropped rather than blocking the
			// probe; the next flush rewrites the file cleanly.
			continue
		}
		b.pending = append(b.pending, result)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read result buffer: %w", err)
	}
	return b, nil
}

// Add appends a result and persists it.
func (b *Buffer) Add(result Result) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.pending = append(b.pending, result)
	if len(b.pending) > maxBufferedResults {
		b.pending = b.pending[len(b.pending)-maxBufferedResults:]
		if err := b.rewriteLocked(); err != nil {
			return err
		}
		return nil
	}

	file, err := os.OpenFile(b.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return fmt.Errorf("append to result buffer: %w", err)
	}
	defer file.Close()

	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	if _, err := file.Write(append(encoded, '\n')); err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	return nil
}

// Peek returns up to max results without removing them.
func (b *Buffer) Peek(max int) []Result {
	b.mu.Lock()
	defer b.mu.Unlock()
	if max > len(b.pending) {
		max = len(b.pending)
	}
	out := make([]Result, max)
	copy(out, b.pending[:max])
	return out
}

// Commit drops the first n results after the server accepted them.
func (b *Buffer) Commit(n int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 {
		return nil
	}
	if n > len(b.pending) {
		n = len(b.pending)
	}
	b.pending = append([]Result(nil), b.pending[n:]...)
	return b.rewriteLocked()
}

// Len reports how many results are waiting.
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.pending)
}

func (b *Buffer) rewriteLocked() error {
	tmp := b.path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return fmt.Errorf("rewrite result buffer: %w", err)
	}
	writer := bufio.NewWriter(file)
	for _, result := range b.pending {
		encoded, err := json.Marshal(result)
		if err != nil {
			file.Close()
			os.Remove(tmp)
			return fmt.Errorf("encode result: %w", err)
		}
		if _, err := writer.Write(append(encoded, '\n')); err != nil {
			file.Close()
			os.Remove(tmp)
			return fmt.Errorf("write result: %w", err)
		}
	}
	if err := writer.Flush(); err != nil {
		file.Close()
		os.Remove(tmp)
		return fmt.Errorf("flush result buffer: %w", err)
	}
	if err := file.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("close result buffer: %w", err)
	}
	if err := os.Rename(tmp, b.path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("replace result buffer: %w", err)
	}
	return nil
}
