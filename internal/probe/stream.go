package probe

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
)

// maxLineBytes bounds a single line read from the server event stream, so a
// malformed or hostile stream cannot exhaust the probe's memory.
const maxLineBytes = 1 << 20

// lineScanner reads bounded lines from a stream.
type lineScanner struct {
	reader *bufio.Reader
}

func newLineScanner(r io.Reader) *lineScanner {
	return &lineScanner{reader: bufio.NewReader(r)}
}

func (s *lineScanner) next() (string, error) {
	var buf bytes.Buffer
	for {
		chunk, isPrefix, err := s.reader.ReadLine()
		if err != nil {
			if buf.Len() == 0 {
				return "", err
			}
			return buf.String(), nil
		}
		buf.Write(chunk)
		if buf.Len() > maxLineBytes {
			return "", fmt.Errorf("stream line exceeds %d bytes", maxLineBytes)
		}
		if !isPrefix {
			return buf.String(), nil
		}
	}
}

// sseEvent is one server-sent event.
type sseEvent struct {
	name string
	data string
}

// eventReader parses the small subset of server-sent events the host emits.
type eventReader struct {
	scanner *lineScanner
}

func newEventReader(r io.Reader) *eventReader {
	return &eventReader{scanner: newLineScanner(r)}
}

func (e *eventReader) next() (sseEvent, error) {
	var event sseEvent
	for {
		line, err := e.scanner.next()
		if err != nil {
			return sseEvent{}, err
		}
		switch {
		case line == "":
			if event.name != "" || event.data != "" {
				return event, nil
			}
		case strings.HasPrefix(line, ":"):
			// A comment frame, used as a keepalive.
		case strings.HasPrefix(line, "event:"):
			event.name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			event.data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
	}
}
