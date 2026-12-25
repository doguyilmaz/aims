package tool

import (
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// PackedExt ends the name of a conversation log its tool has compressed.
const PackedExt = ".zst"

// packedWindow is the most of a compressed log the decoder keeps in memory:
// what the format asks every decoder to support, and four times what Codex
// needs.
const packedWindow = 8 << 20

func Packed(path string) bool { return strings.HasSuffix(path, PackedExt) }

// Unpack reads a compressed log as a stream.
func Unpack(r io.Reader) (io.ReadCloser, error) {
	d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true), zstd.WithDecoderMaxWindow(packedWindow))
	if err != nil {
		return nil, err
	}
	return d.IOReadCloser(), nil
}

// UnpackedSize is the size of the log in the compressed file, -1 when the
// file does not say.
func UnpackedSize(f io.ReaderAt) int64 {
	b := make([]byte, zstd.HeaderMaxSize)
	n, _ := f.ReadAt(b, 0)
	var h zstd.Header
	if h.Decode(b[:n]) != nil || !h.HasFCS {
		return -1
	}
	return int64(h.FrameContentSize)
}

// OpenLog opens a conversation log, compressed or not, to be read from its
// start.
func OpenLog(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil || !Packed(path) {
		return f, err
	}
	r, err := Unpack(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return packedLog{r, f}, nil
}

type packedLog struct {
	io.ReadCloser
	file *os.File
}

func (l packedLog) Close() error {
	l.ReadCloser.Close()
	return l.file.Close()
}
