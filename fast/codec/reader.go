// Package codec implements the FAST 1.1 stop-bit primitive encodings.
package codec

import "errors"

var (
	ErrUnexpectedEOF = errors.New("fast: unexpected end of buffer")
	ErrOverflow      = errors.New("fast: value overflows 64 bits")
)

// Reader decodes FAST primitives from a byte slice without allocating
// (except for the string helpers).
type Reader struct {
	buf []byte
	pos int
}

func NewReader(buf []byte) *Reader { return &Reader{buf: buf} }

// Reset points the reader at a new buffer so it can be reused.
func (r *Reader) Reset(buf []byte) { r.buf, r.pos = buf, 0 }

// Pos returns the number of bytes consumed.
func (r *Reader) Pos() int { return r.pos }

// Remaining returns the number of unread bytes.
func (r *Reader) Remaining() int { return len(r.buf) - r.pos }

// PMap is a decoded presence map. Bits are consumed MSB first; bits past the
// transmitted end read as zero.
type PMap struct {
	bits []byte // aliases the input buffer, stop bits included
	idx  int
}

// ReadPMap reads a presence map.
func (r *Reader) ReadPMap() (PMap, error) {
	start := r.pos
	for r.pos < len(r.buf) {
		b := r.buf[r.pos]
		r.pos++
		if b&0x80 != 0 {
			return PMap{bits: r.buf[start:r.pos]}, nil
		}
	}
	return PMap{}, ErrUnexpectedEOF
}

// Next returns the next presence bit.
func (p *PMap) Next() bool {
	byteIdx, bit := p.idx/7, p.idx%7
	p.idx++
	if byteIdx >= len(p.bits) {
		return false
	}
	return p.bits[byteIdx]&(0x40>>uint(bit)) != 0
}

// ReadUint64 reads a non-nullable unsigned integer.
func (r *Reader) ReadUint64() (uint64, error) {
	var v uint64
	for n := 0; r.pos < len(r.buf); n++ {
		b := r.buf[r.pos]
		r.pos++
		// The 10th group may only add the single top bit.
		if n > 9 || (n == 9 && v >= 1<<57) {
			return 0, ErrOverflow
		}
		v = v<<7 | uint64(b&0x7F)
		if b&0x80 != 0 {
			return v, nil
		}
	}
	return 0, ErrUnexpectedEOF
}

// ReadNullableUint64 reads a nullable unsigned integer; ok is false for null.
func (r *Reader) ReadNullableUint64() (v uint64, ok bool, err error) {
	v, err = r.ReadUint64()
	if err != nil || v == 0 {
		return 0, false, err
	}
	return v - 1, true, nil
}

// ReadInt64 reads a non-nullable signed integer.
func (r *Reader) ReadInt64() (int64, error) {
	if r.pos >= len(r.buf) {
		return 0, ErrUnexpectedEOF
	}
	var v int64
	if r.buf[r.pos]&0x40 != 0 {
		v = -1
	}
	for n := 0; r.pos < len(r.buf); n++ {
		b := r.buf[r.pos]
		r.pos++
		if n > 9 {
			return 0, ErrOverflow
		}
		v = v<<7 | int64(b&0x7F)
		if b&0x80 != 0 {
			return v, nil
		}
	}
	return 0, ErrUnexpectedEOF
}

// ReadNullableInt64 reads a nullable signed integer; ok is false for null.
func (r *Reader) ReadNullableInt64() (v int64, ok bool, err error) {
	v, err = r.ReadInt64()
	if err != nil || v == 0 {
		return 0, false, err
	}
	if v > 0 {
		v--
	}
	return v, true, nil
}

// readASCII returns the 7-bit payload (stop bit cleared) as a fresh slice.
func (r *Reader) readASCII() ([]byte, error) {
	start := r.pos
	for r.pos < len(r.buf) {
		b := r.buf[r.pos]
		r.pos++
		if b&0x80 != 0 {
			out := make([]byte, r.pos-start)
			copy(out, r.buf[start:r.pos])
			out[len(out)-1] &= 0x7F
			return out, nil
		}
	}
	return nil, ErrUnexpectedEOF
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}

// ReadASCII reads a non-nullable ASCII string.
func (r *Reader) ReadASCII() (string, error) {
	raw, err := r.readASCII()
	if err != nil {
		return "", err
	}
	if allZero(raw) {
		return string(raw[:len(raw)-1]), nil
	}
	return string(raw), nil
}

// ReadNullableASCII reads a nullable ASCII string; ok is false for null.
func (r *Reader) ReadNullableASCII() (s string, ok bool, err error) {
	raw, err := r.readASCII()
	if err != nil {
		return "", false, err
	}
	if allZero(raw) {
		if len(raw) == 1 {
			return "", false, nil
		}
		return string(raw[:len(raw)-2]), true, nil
	}
	return string(raw), true, nil
}

// ReadBytes reads a non-nullable byte vector. The result aliases the input.
func (r *Reader) ReadBytes() ([]byte, error) {
	n, err := r.ReadUint64()
	if err != nil {
		return nil, err
	}
	return r.take(n)
}

// ReadNullableBytes reads a nullable byte vector; ok is false for null.
func (r *Reader) ReadNullableBytes() (b []byte, ok bool, err error) {
	n, ok, err := r.ReadNullableUint64()
	if err != nil || !ok {
		return nil, false, err
	}
	b, err = r.take(n)
	return b, err == nil, err
}

func (r *Reader) take(n uint64) ([]byte, error) {
	if n > uint64(r.Remaining()) {
		return nil, ErrUnexpectedEOF
	}
	b := r.buf[r.pos : r.pos+int(n)]
	r.pos += int(n)
	return b, nil
}
