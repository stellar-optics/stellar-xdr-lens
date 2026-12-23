package lens

import (
	"bytes"
	"io"
)

// RedactingWriter applies RedactAddresses to text as it streams through. It
// buffers only the current, incomplete line: addresses never span a newline, so
// every complete line can be redacted and written immediately. The buffer holds
// at most one line, which keeps memory bounded by the longest line rather than
// by the total stream size.
//
// RedactingWriter does not close or flush its destination. Close flushes the
// final line, including a last line with no trailing newline.
type RedactingWriter struct {
	dst     io.Writer
	pending []byte
}

// NewRedactingWriter returns a writer that redacts Stellar addresses in each
// line written to dst. Writes are forwarded to dst as complete lines arrive.
func NewRedactingWriter(dst io.Writer) *RedactingWriter {
	return &RedactingWriter{dst: dst}
}

// maxRedactChunk caps how many complete lines are redacted in one pass. The
// cap keeps the temporary string bounded even when a caller hands Write a very
// large buffer.
const maxRedactChunk = 64 << 10

// Write redacts and forwards every complete line in p. The trailing incomplete
// line is retained and prepended to the next Write, so an address split across
// Write calls is still recognized. Complete lines are redacted in bounded
// batches: addresses cannot span a newline, so one pass over a run of complete
// lines produces the same result as one pass per line. It returns len(p) when
// all input was accepted; an underlying write error is returned with a zero
// count.
func (w *RedactingWriter) Write(p []byte) (int, error) {
	accepted := len(p)
	for len(p) > 0 {
		if len(w.pending) > 0 {
			index := bytes.IndexByte(p, '\n')
			if index < 0 {
				w.pending = append(w.pending, p...)
				return accepted, nil
			}
			w.pending = append(w.pending, p[:index+1]...)
			if err := w.writeRedacted(w.pending); err != nil {
				return 0, err
			}
			w.pending = w.pending[:0]
			p = p[index+1:]
			continue
		}

		limit := len(p)
		if limit > maxRedactChunk {
			limit = maxRedactChunk
		}
		index := bytes.LastIndexByte(p[:limit], '\n')
		if index < 0 {
			if limit == len(p) {
				w.pending = append(w.pending, p...)
				return accepted, nil
			}
			// The capped prefix has no newline but a later one exists: forward
			// the first complete line so the cap cannot stall progress.
			index = bytes.IndexByte(p[limit:], '\n')
			if index < 0 {
				w.pending = append(w.pending, p...)
				return accepted, nil
			}
			index += limit
		}
		if err := w.writeRedacted(p[:index+1]); err != nil {
			return 0, err
		}
		p = p[index+1:]
	}
	return accepted, nil
}

// Close flushes a final line that had no trailing newline. It does not close
// the destination.
func (w *RedactingWriter) Close() error {
	if len(w.pending) == 0 {
		return nil
	}
	err := w.writeRedacted(w.pending)
	w.pending = nil
	return err
}

// PendingBytes reports how many bytes are buffered for the current incomplete
// line. It is useful for monitoring that streaming memory stays bounded.
func (w *RedactingWriter) PendingBytes() int {
	return len(w.pending)
}

func (w *RedactingWriter) writeRedacted(line []byte) error {
	return writeStringAll(w.dst, RedactAddresses(string(line)))
}

// writeStringAll forwards s completely, tolerating short writes. A writer that
// accepts zero bytes without an error is treated as io.ErrShortWrite rather
// than spinning forever.
func writeStringAll(dst io.Writer, s string) error {
	for len(s) > 0 {
		n, err := io.WriteString(dst, s)
		if n > 0 {
			s = s[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
