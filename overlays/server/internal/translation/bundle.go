package translation

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/pierrec/lz4/v4"

	"lunar-tear/server/mobile/unityasset"
)

// Mask is the inverse of unityasset.Unmask: marker 0x31 masks bytes 1 to 255,
// 0x32 every byte from 1; byte 0 becomes the marker.
func Mask(plain []byte, name string, marker byte) []byte {
	out := bytes.Clone(plain)
	if len(out) == 0 {
		return out
	}
	n := len(out)
	if marker == 0x31 {
		n = min(256, n)
	}
	mask := unityasset.MaskBytes(name)
	for i := 1; i < n && len(mask) > 0; i++ {
		out[i] ^= mask[i%len(mask)]
	}
	out[0] = marker
	return out
}

type bundleFile struct {
	version       uint32
	unityVersion  string
	unityRevision string
	flags         uint32
	hash          []byte
	nodeFlags     uint32
	nodeName      string
	data          []byte
}

type byteReader struct {
	b   []byte
	p   int
	err error
}

// take returns the next n bytes, or nil (and records an error) when they are
// not there; it never allocates, so a damaged length cannot ask for gigabytes.
func (r *byteReader) take(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.b)-r.p {
		if r.err == nil {
			r.err = errors.New("unexpected end of data")
		}
		return nil
	}
	s := r.b[r.p : r.p+n]
	r.p += n
	return s
}

// left is how many bytes remain.
func (r *byteReader) left() int { return max(len(r.b)-r.p, 0) }

// count reads a u32 count of items at least size bytes each, failing when the
// remaining bytes cannot hold that many.
func (r *byteReader) count(o binary.ByteOrder, size int) int {
	n := int(r.u32(o))
	if r.err == nil && n > r.left()/size {
		r.err = fmt.Errorf("count %d does not fit in %d bytes", n, r.left())
	}
	if r.err != nil {
		return 0
	}
	return n
}

func (r *byteReader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *byteReader) u16(o binary.ByteOrder) uint16 {
	if b := r.take(2); b != nil {
		return o.Uint16(b)
	}
	return 0
}

func (r *byteReader) u32(o binary.ByteOrder) uint32 {
	if b := r.take(4); b != nil {
		return o.Uint32(b)
	}
	return 0
}

func (r *byteReader) u64(o binary.ByteOrder) uint64 {
	if b := r.take(8); b != nil {
		return o.Uint64(b)
	}
	return 0
}

// maxTextBytes caps any size read from a text bundle (the largest is well under 1 MB).
const maxTextBytes = 64 << 20

func (r *byteReader) cstring() string {
	if r.err != nil {
		return ""
	}
	end := bytes.IndexByte(r.b[r.p:], 0)
	if end < 0 {
		r.err = errors.New("unterminated string")
		return ""
	}
	s := string(r.b[r.p : r.p+end])
	r.p += end + 1
	return s
}

func (r *byteReader) align(n int) { r.p = (r.p + n - 1) / n * n }

func uncompress(flags uint32, src []byte, size int) ([]byte, error) {
	if size < 0 || size > maxTextBytes {
		return nil, fmt.Errorf("size %d is out of range", size)
	}
	switch flags & 0x3f {
	case 0:
		return src, nil
	case 2, 3:
		out := make([]byte, size)
		n, err := lz4.UncompressBlock(src, out)
		if err != nil {
			return nil, fmt.Errorf("lz4: %w", err)
		}
		return out[:n], nil
	}
	return nil, fmt.Errorf("compression %d is not supported", flags&0x3f)
}

func compressHC(src []byte) ([]byte, bool) {
	dst := make([]byte, lz4.CompressBlockBound(len(src)))
	n, err := lz4.CompressBlockHC(src, dst, lz4.Level9, nil, nil)
	if err != nil || n == 0 || n >= len(src) {
		return src, false
	}
	return dst[:n], true
}
