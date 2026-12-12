// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"io"
)

type chunkedWriter struct {
	wr    io.Writer
	chunk int
}

// NewChunkedWriter returns a writer which writes bytes in chunks of specified size.
func NewChunkedWriter(wr io.Writer, chunk int) io.Writer {
	return &chunkedWriter{wr, chunk}
}

func (w *chunkedWriter) Write(p []byte) (int, error) {
	var nn int
	for nn < len(p) {
		end := min(nn+w.chunk, len(p))
		n, err := w.wr.Write(p[nn:end])
		if err != nil {
			return nn, err
		}
		nn += n
	}

	return nn, nil
}
