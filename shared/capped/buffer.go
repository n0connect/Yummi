// Package capped bounds how much of a program's output is held in memory.
package capped

import "bytes"

// TruncationMark ends the text of a Buffer that got more than it keeps.
const TruncationMark = "\n... [truncated]"

// Buffer is an io.Writer that takes everything and keeps the first bytes up to its
// limit, so that a program never blocks or fails over its own output.
type Buffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

// New returns a Buffer that keeps limit bytes.
func New(limit int) *Buffer {
	b := &Buffer{limit: max(limit, 0)}
	b.buf.Grow(min(b.limit, 4096))
	return b
}

// Write implements io.Writer. It never fails and always reports len(p).
func (b *Buffer) Write(p []byte) (int, error) {
	keep := min(b.limit-b.buf.Len(), len(p))
	b.buf.Write(p[:keep])
	b.truncated = b.truncated || keep < len(p)
	return len(p), nil
}

// Len is how many bytes are kept.
func (b *Buffer) Len() int { return b.buf.Len() }

// Truncated reports whether something was left out.
func (b *Buffer) Truncated() bool { return b.truncated }

// String is the kept output, with TruncationMark when it is not all of it.
func (b *Buffer) String() string {
	if b.truncated {
		return b.buf.String() + TruncationMark
	}
	return b.buf.String()
}
