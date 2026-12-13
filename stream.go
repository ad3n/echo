package echo

import (
	"io"
	"sync"
)

type streamBuffer [32 << 10]byte

var streamBufferPool = sync.Pool{New: newStreamBuffer}

func newStreamBuffer() any {
	return new(streamBuffer)
}

func copyStream(dst *delayedStatusWriter, src io.Reader) error {
	if wt, ok := src.(io.WriterTo); ok {
		_, err := wt.WriteTo(dst)
		return err
	}

	buf := streamBufferPool.Get().(*streamBuffer)
	size := len(buf)
	defer func() {
		clear(buf[:size])
		streamBufferPool.Put(buf)
	}()

	if limited, ok := src.(*io.LimitedReader); ok && limited.N < int64(size) {
		size = int(max(1, limited.N))
	}

	_, err := io.CopyBuffer(dst, src, buf[:size:size])
	return err
}
