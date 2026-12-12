package probe

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// maxBufferedResults bounds the on-disk backlog so a probe that stays offline
// for a long time cannot fill its disk.
const maxBufferedResults = 100000

// defaultCompactMinBytes is the consumed prefix size at which a commit folds
// the file instead of leaving the dead prefix in place. Compaction only runs
// once at least half the file is consumed, so the bytes it rewrites are
// amortised against the bytes appended since the last fold.
const defaultCompactMinBytes = 4 << 20

// maxScanLineBytes bounds one line read back from the results file, so a heap
// of bytes left by a torn write cannot make the probe allocate without limit
// while it is loading its backlog.
const maxScanLineBytes = 1 << 20

type lineRange struct {
	start, end int64
}

// Buffer is a durable queue of results waiting to reach the server. Results
// survive a restart, which is what lets a probe that was offline for hours
// backfill its history once it reconnects.
//
// The queue is file-backed: results live in an append-only file and only a
// compact index of line offsets is held in memory, so an offline probe's RAM
// does not grow with its backlog. Committing advances a head offset that is
// persisted in a sidecar file (path + ".head"); the consumed prefix is
// reclaimed later by compaction, which writes the pending lines to the next
// generation file and only then swings the sidecar over. A crash therefore
// always finds either the old generation with its old offset or the new one
// with offset zero, never a half-moved file.
type Buffer struct {
	mu        sync.Mutex
	path      string
	headPath  string
	gen       int
	writeFile *os.File
	readFile  *os.File
	// lines holds the pending lines of the current generation file in
	// order; lines[head] is the oldest uncommitted result. Entries before
	// head are committed and only exist until the next compaction.
	lines           []lineRange
	head            int
	fileSize        int64
	maxResults      int
	compactMinBytes int64
}

// OpenBuffer loads any backlog from path and returns a ready buffer.
func OpenBuffer(path string) (*Buffer, error) {
	return openBuffer(path, maxBufferedResults, defaultCompactMinBytes)
}

func openBuffer(path string, maxResults int, compactMinBytes int64) (*Buffer, error) {
	if maxResults <= 0 {
		maxResults = maxBufferedResults
	}
	if compactMinBytes <= 0 {
		compactMinBytes = defaultCompactMinBytes
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create buffer directory: %w", err)
	}
	b := &Buffer{
		path:            path,
		headPath:        path + ".head",
		maxResults:      maxResults,
		compactMinBytes: compactMinBytes,
	}

	gen, offset := b.readHead()
	genPath := b.genPath(gen)
	if info, err := os.Stat(genPath); err != nil {
		// The generation the sidecar points at is gone (or never existed):
		// fall back to the original file at offset zero rather than
		// inventing a backlog.
		gen, offset = 0, 0
		genPath = b.genPath(gen)
	} else if offset > info.Size() {
		// The sidecar points past the end of its file; trust the file.
		offset = 0
	}
	b.gen = gen

	endsWithNewline, err := b.scan(genPath, offset)
	if err != nil {
		return nil, err
	}
	if b.fileSize > 0 && !endsWithNewline {
		// The previous writer died mid-line. Terminate the torn fragment so
		// the next append starts on its own line instead of merging into the
		// debris; the fragment itself is invalid JSON and stays skipped.
		f, err := os.OpenFile(genPath, os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return nil, fmt.Errorf("terminate torn result line: %w", err)
		}
		if _, err := f.Write([]byte("\n")); err != nil {
			f.Close()
			return nil, fmt.Errorf("terminate torn result line: %w", err)
		}
		f.Close()
		b.fileSize++
	}

	if excess := b.countLocked() - b.maxResults; excess > 0 {
		b.head += excess
		// Best effort: if this write fails, the next open re-trims the same
		// way, so the backlog still never exceeds the cap after a restart.
		_ = b.persistHeadLocked()
	}
	b.cleanupOrphans()
	return b, nil
}

// scan indexes the valid lines of the generation file at or after offset.
// Lines before offset were committed by a previous incarnation and are only
// counted toward the file size. Invalid lines (torn writes) are skipped.
func (b *Buffer) scan(genPath string, offset int64) (endsWithNewline bool, err error) {
	file, err := os.Open(genPath)
	if err != nil {
		if os.IsNotExist(err) {
			return true, nil
		}
		return false, fmt.Errorf("open result buffer: %w", err)
	}
	defer file.Close()

	reader := bufio.NewReaderSize(file, 64<<10)
	var pos int64
	endsWithNewline = true
	for {
		line, consumed, lineEndsWithNewline, tooLong, readErr := readLineLimited(reader, maxScanLineBytes)
		if consumed > 0 {
			start := pos
			pos += consumed
			endsWithNewline = lineEndsWithNewline
			if start >= offset && !tooLong && json.Valid(line) {
				b.lines = append(b.lines, lineRange{start: start, end: pos})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return false, fmt.Errorf("read result buffer: %w", readErr)
		}
	}
	b.fileSize = pos
	return endsWithNewline, nil
}

// readLineLimited reads one newline-terminated line. A line past the limit is
// consumed but reported tooLong with no payload, mirroring the old scanner's
// refusal to hold a torn giant in memory. consumed always counts every byte
// the line occupied in the file — including the discarded ones — because the
// next line's offset depends on it.
func readLineLimited(reader *bufio.Reader, limit int) (line []byte, consumed int64, endsWithNewline bool, tooLong bool, err error) {
	for {
		fragment, readErr := reader.ReadSlice('\n')
		consumed += int64(len(fragment))
		if !tooLong {
			line = append(line, fragment...)
			if len(line) > limit {
				tooLong = true
				line = nil
			}
		}
		if readErr == bufio.ErrBufferFull {
			continue
		}
		endsWithNewline = readErr == nil && len(fragment) > 0
		return line, consumed, endsWithNewline, tooLong, readErr
	}
}

// Add appends a result and persists it.
func (b *Buffer) Add(result Result) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	encoded, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	if err := b.ensureWriteLocked(); err != nil {
		return err
	}
	line := append(encoded, '\n')
	start := b.fileSize
	n, err := b.writeFile.Write(line)
	b.fileSize += int64(n)
	if err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	if n != len(line) {
		return fmt.Errorf("write result: short write %d of %d bytes", n, len(line))
	}
	b.lines = append(b.lines, lineRange{start: start, end: start + int64(n)})

	// Over the cap the oldest results make room, exactly as the rewrite-based
	// buffer did, but advancing the head is O(1); the prefix bytes are folded
	// away by the amortised compaction instead of a rewrite per append.
	if excess := b.countLocked() - b.maxResults; excess > 0 {
		b.head += excess
		// Persist the trim so the dropped results stay dropped across a
		// restart even if the cap is later raised; best effort, as an
		// unpersisted trim is re-applied by the open-time trim above. The
		// sidecar rewrite is a few bytes next to the append that caused it,
		// unlike the whole-file rewrite the old buffer did per drop.
		_ = b.persistHeadLocked()
		b.maybeCompactLocked()
	}
	return nil
}

// Peek returns up to max results without removing them.
func (b *Buffer) Peek(max int) []Result {
	b.mu.Lock()
	defer b.mu.Unlock()

	n := max
	if count := b.countLocked(); n > count {
		n = count
	}
	if n <= 0 {
		return nil
	}
	out := make([]Result, 0, n)
	for i := 0; i < n; i++ {
		data, err := b.readRangeLocked(b.lines[b.head+i])
		if err != nil {
			continue
		}
		if len(data) > 0 && data[len(data)-1] == '\n' {
			data = data[:len(data)-1]
		}
		var result Result
		if err := json.Unmarshal(data, &result); err != nil {
			// Lines are validated when appended or scanned, so this is only
			// reachable if the file was changed behind the buffer's back.
			continue
		}
		out = append(out, result)
	}
	return out
}

// Commit drops the first n results after the server accepted them. Only the
// persisted head offset moves; the bytes are reclaimed by compaction, except
// when the queue drains completely, which truncates the file in place.
func (b *Buffer) Commit(n int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 {
		return nil
	}
	if count := b.countLocked(); n > count {
		n = count
		if n == 0 {
			return nil
		}
	}
	b.head += n

	if b.head == len(b.lines) {
		b.lines = b.lines[:0]
		b.head = 0
		b.fileSize = 0
		if b.writeFile != nil {
			if err := b.writeFile.Truncate(0); err != nil {
				return fmt.Errorf("truncate drained result buffer: %w", err)
			}
		} else if err := os.Truncate(b.genPath(b.gen), 0); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("truncate drained result buffer: %w", err)
		}
		return b.persistHeadLocked()
	}

	if err := b.persistHeadLocked(); err != nil {
		return err
	}
	b.maybeCompactLocked()
	return nil
}

// Len reports how many results are waiting.
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.countLocked()
}

func (b *Buffer) countLocked() int {
	return len(b.lines) - b.head
}

func (b *Buffer) headOffsetLocked() int64 {
	if b.head < len(b.lines) {
		return b.lines[b.head].start
	}
	return b.fileSize
}

func (b *Buffer) genPath(gen int) string {
	if gen <= 0 {
		return b.path
	}
	stem := strings.TrimSuffix(b.path, filepath.Ext(b.path))
	return fmt.Sprintf("%s.%d%s", stem, gen, filepath.Ext(b.path))
}

func (b *Buffer) readHead() (gen int, offset int64) {
	data, err := os.ReadFile(b.headPath)
	if err != nil {
		return 0, 0
	}
	if _, err := fmt.Sscanf(string(data), "%d %d", &gen, &offset); err != nil || gen < 0 || offset < 0 {
		return 0, 0
	}
	return gen, offset
}

// persistHeadLocked records the current generation and head offset. The
// write goes to a temporary file renamed over the sidecar, so a crash leaves
// either the old or the new contents, never a torn one.
func (b *Buffer) persistHeadLocked() error {
	tmp := b.headPath + ".tmp"
	content := fmt.Sprintf("%d %d\n", b.gen, b.headOffsetLocked())
	if err := os.WriteFile(tmp, []byte(content), 0o640); err != nil {
		return fmt.Errorf("persist result buffer head: %w", err)
	}
	if err := os.Rename(tmp, b.headPath); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("persist result buffer head: %w", err)
	}
	return nil
}

func (b *Buffer) ensureWriteLocked() error {
	if b.writeFile != nil {
		return nil
	}
	file, err := os.OpenFile(b.genPath(b.gen), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return fmt.Errorf("append to result buffer: %w", err)
	}
	b.writeFile = file
	return nil
}

func (b *Buffer) readRangeLocked(r lineRange) ([]byte, error) {
	if b.readFile == nil {
		file, err := os.Open(b.genPath(b.gen))
		if err != nil {
			return nil, err
		}
		b.readFile = file
	}
	buf := make([]byte, r.end-r.start)
	if _, err := b.readFile.ReadAt(buf, r.start); err != nil {
		return nil, err
	}
	return buf, nil
}

// maybeCompactLocked folds the consumed prefix away once it is both large in
// absolute terms and at least half the file, so each byte is copied O(1)
// times across compactions instead of once per committed batch. Failures are
// swallowed: compaction is housekeeping, a later commit retries it.
func (b *Buffer) maybeCompactLocked() {
	head := b.headOffsetLocked()
	if b.head == 0 || head < b.compactMinBytes || head*2 < b.fileSize {
		return
	}
	_ = b.compactLocked()
}

// compactLocked writes the pending lines to the next generation file, swings
// the sidecar to it, and only then removes the old generation. Until the
// swing, the old file plus the old sidecar still describe the same queue.
func (b *Buffer) compactLocked() error {
	newGen := b.gen + 1
	newPath := b.genPath(newGen)
	tmpPath := newPath + ".tmp"

	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(tmp)
	var newSize int64
	newLines := make([]lineRange, 0, b.countLocked())
	fail := func(err error) error {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	for i := b.head; i < len(b.lines); i++ {
		data, err := b.readRangeLocked(b.lines[i])
		if err != nil {
			return fail(err)
		}
		if _, err := writer.Write(data); err != nil {
			return fail(err)
		}
		newLines = append(newLines, lineRange{start: newSize, end: newSize + int64(len(data))})
		newSize += int64(len(data))
	}
	if err := writer.Flush(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}

	oldPath := b.genPath(b.gen)
	if b.writeFile != nil {
		b.writeFile.Close()
		b.writeFile = nil
	}
	if b.readFile != nil {
		b.readFile.Close()
		b.readFile = nil
	}
	if err := os.Rename(tmpPath, newPath); err != nil {
		return err
	}
	b.gen = newGen
	b.lines = newLines
	b.head = 0
	b.fileSize = newSize

	if err := b.persistHeadLocked(); err != nil {
		// The old generation file is still on disk with the old sidecar
		// pointing at it, so a restart recovers the same queue from there;
		// the next persist swings the sidecar to this generation.
		return err
	}
	os.Remove(oldPath)
	return nil
}

// cleanupOrphans removes generation files and temporaries that no sidecar
// points at, left behind by a crash mid-compaction.
func (b *Buffer) cleanupOrphans() {
	dir := filepath.Dir(b.path)
	base := filepath.Base(b.path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	ext := filepath.Ext(base)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".tmp") && strings.HasPrefix(name, stem+".") {
			os.Remove(filepath.Join(dir, name))
			continue
		}
		if name == base || !strings.HasPrefix(name, stem+".") || !strings.HasSuffix(name, ext) {
			continue
		}
		middle := name[len(stem)+1 : len(name)-len(ext)]
		if n, err := strconv.Atoi(middle); err == nil && n != b.gen {
			os.Remove(filepath.Join(dir, name))
		}
	}
}
