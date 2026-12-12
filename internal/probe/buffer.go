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
//
// The JSONL file is the queue: the buffer keeps only the count of valid
// lines in memory and streams the file for every operation, so RAM stays
// O(batch) however long the probe was offline. The previous design mirrored
// the whole backlog in a []Result slice, which made a long outage a memory
// problem on top of a disk one.
type Buffer struct {
	mu         sync.Mutex
	path       string
	count      int // valid results currently in the file
	maxResults int
}

// OpenBuffer counts the valid backlog already at path (streaming, without
// retaining it) and returns a ready buffer.
func OpenBuffer(path string) (*Buffer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create buffer directory: %w", err)
	}
	b := &Buffer{path: path, maxResults: maxBufferedResults}

	count, err := countValidResults(path)
	if err != nil {
		return nil, fmt.Errorf("read result buffer: %w", err)
	}
	b.count = count
	return b, nil
}

// Add appends a result and persists it.
func (b *Buffer) Add(result Result) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	file, err := os.OpenFile(b.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return fmt.Errorf("append to result buffer: %w", err)
	}
	_, writeErr := file.Write(append(encoded, '\n'))
	closeErr := file.Close()
	if writeErr != nil {
		return fmt.Errorf("write result: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close result buffer: %w", closeErr)
	}
	b.count++

	if limit := b.capLimit(); b.count > limit {
		dropped, err := b.dropFirstLocked(b.count - limit)
		if err != nil {
			return err
		}
		b.count -= dropped
	}
	return nil
}

// Peek returns up to max results without removing them, streaming the
// oldest lines from the file.
func (b *Buffer) Peek(max int) []Result {
	b.mu.Lock()
	defer b.mu.Unlock()

	if max <= 0 || b.count == 0 {
		return nil
	}
	out := make([]Result, 0, min(max, b.count))
	// A scan error (file removed under us, an overlong line) ends the peek
	// with whatever was collected; the caller retries on the next tick.
	_ = scanBufferLines(b.path, func(line []byte) bool {
		if len(line) == 0 {
			return true
		}
		var result Result
		if err := json.Unmarshal(line, &result); err != nil {
			// A partially written or corrupt line is skipped rather than
			// blocking the probe; the next commit rewrites it away.
			return true
		}
		out = append(out, result)
		return len(out) < max
	})
	return out
}

// Commit drops the first n results after the server accepted them.
func (b *Buffer) Commit(n int) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if n <= 0 {
		return nil
	}
	if n > b.count {
		n = b.count
	}
	if n == 0 {
		return nil
	}
	dropped, err := b.dropFirstLocked(n)
	if err != nil {
		return err
	}
	b.count -= dropped
	return nil
}

// Len reports how many results are waiting.
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.count
}

// capLimit resolves the backlog bound, tolerating zero-value buffers.
func (b *Buffer) capLimit() int {
	if b.maxResults > 0 {
		return b.maxResults
	}
	return maxBufferedResults
}

// dropFirstLocked rewrites the file without its first n valid results,
// copying the remaining lines through. Corrupt and empty lines are dropped
// along the way. It returns how many valid results were actually dropped.
func (b *Buffer) dropFirstLocked(n int) (int, error) {
	tmp := b.path + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return 0, fmt.Errorf("rewrite result buffer: %w", err)
	}
	writer := bufio.NewWriter(out)

	dropped := 0
	var writeErr error
	scanErr := scanBufferLines(b.path, func(line []byte) bool {
		if len(line) == 0 {
			return true
		}
		var result Result
		if err := json.Unmarshal(line, &result); err != nil {
			return true
		}
		if dropped < n {
			dropped++
			return true
		}
		if _, err := writer.Write(line); err != nil {
			writeErr = err
			return false
		}
		if err := writer.WriteByte('\n'); err != nil {
			writeErr = err
			return false
		}
		return true
	})
	if scanErr != nil {
		out.Close()
		os.Remove(tmp)
		return 0, fmt.Errorf("read result buffer: %w", scanErr)
	}
	if writeErr != nil {
		out.Close()
		os.Remove(tmp)
		return 0, fmt.Errorf("write result: %w", writeErr)
	}
	if err := writer.Flush(); err != nil {
		out.Close()
		os.Remove(tmp)
		return 0, fmt.Errorf("flush result buffer: %w", err)
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return 0, fmt.Errorf("close result buffer: %w", err)
	}
	if err := os.Rename(tmp, b.path); err != nil {
		os.Remove(tmp)
		return 0, fmt.Errorf("replace result buffer: %w", err)
	}
	return dropped, nil
}

func countValidResults(path string) (int, error) {
	count := 0
	err := scanBufferLines(path, func(line []byte) bool {
		if len(line) == 0 {
			return true
		}
		var result Result
		if err := json.Unmarshal(line, &result); err == nil {
			count++
		}
		return true
	})
	if os.IsNotExist(err) {
		return 0, nil
	}
	return count, err
}

// scanBufferLines streams path line by line, stopping early when fn
// returns false. A missing file is reported as the os.Open error so
// callers can treat it as an empty buffer.
func scanBufferLines(path string, fn func(line []byte) bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for scanner.Scan() {
		if !fn(scanner.Bytes()) {
			break
		}
	}
	return scanner.Err()
}
