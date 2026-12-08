package codec

import (
	"bytes"
	"math"
	"testing"
)

func TestSpecVectors(t *testing.T) {
	// Examples from the FAST 1.1 specification.
	if got := AppendUint64(nil, 942755); !bytes.Equal(got, []byte{0x39, 0x45, 0xA3}) {
		t.Errorf("uint 942755 = %x", got)
	}
	if got := AppendUint64(nil, 0); !bytes.Equal(got, []byte{0x80}) {
		t.Errorf("uint 0 = %x", got)
	}
	if got := AppendInt64(nil, -7942755); !bytes.Equal(got, []byte{0x7C, 0x1B, 0x1B, 0x9D}) {
		t.Errorf("int -7942755 = %x", got)
	}
	if got := AppendInt64(nil, 8192); !bytes.Equal(got, []byte{0x00, 0x40, 0x80}) {
		t.Errorf("int 8192 = %x", got)
	}
	if got := AppendASCII(nil, "ABC"); !bytes.Equal(got, []byte{0x41, 0x42, 0xC3}) {
		t.Errorf("ascii ABC = %x", got)
	}
}

func TestIntRoundTrip(t *testing.T) {
	vals := []int64{0, 1, -1, 63, 64, -64, -65, 8191, 8192, -8192, -8193,
		math.MaxInt64, math.MinInt64}
	for _, v := range vals {
		r := NewReader(AppendInt64(nil, v))
		got, err := r.ReadInt64()
		if err != nil || got != v || r.Remaining() != 0 {
			t.Errorf("int %d -> %d, %v", v, got, err)
		}
		r = NewReader(AppendNullableInt64(nil, v, true))
		n, ok, err := r.ReadNullableInt64()
		if v != math.MaxInt64 && (err != nil || !ok || n != v) {
			t.Errorf("nullable int %d -> %d %v %v", v, n, ok, err)
		}
	}
}

func TestUintRoundTrip(t *testing.T) {
	for _, v := range []uint64{0, 1, 127, 128, 16383, 16384, math.MaxUint64} {
		got, err := NewReader(AppendUint64(nil, v)).ReadUint64()
		if err != nil || got != v {
			t.Errorf("uint %d -> %d, %v", v, got, err)
		}
	}
	if _, ok, _ := NewReader(AppendNullableUint64(nil, 0, false)).ReadNullableUint64(); ok {
		t.Error("null uint decoded as present")
	}
	if v, ok, _ := NewReader(AppendNullableUint64(nil, 0, true)).ReadNullableUint64(); !ok || v != 0 {
		t.Error("nullable uint 0 mismatch")
	}
	over := []byte{0x7F, 0x7F, 0x7F, 0x7F, 0x7F, 0x7F, 0x7F, 0x7F, 0x7F, 0xFF}
	if _, err := NewReader(over).ReadUint64(); err != ErrOverflow {
		t.Errorf("want overflow, got %v", err)
	}
}

func TestASCII(t *testing.T) {
	for _, s := range []string{"", "A", "hello", "\x00", "\x00\x00"} {
		got, err := NewReader(AppendASCII(nil, s)).ReadASCII()
		if err != nil || got != s {
			t.Errorf("ascii %q -> %q, %v", s, got, err)
		}
		got, ok, err := NewReader(AppendNullableASCII(nil, s, true)).ReadNullableASCII()
		if err != nil || !ok || got != s {
			t.Errorf("nullable ascii %q -> %q %v %v", s, got, ok, err)
		}
	}
	if _, ok, _ := NewReader(AppendNullableASCII(nil, "", false)).ReadNullableASCII(); ok {
		t.Error("null string decoded as present")
	}
}

func TestBytes(t *testing.T) {
	in := []byte{1, 2, 3}
	got, err := NewReader(AppendBytes(nil, in)).ReadBytes()
	if err != nil || !bytes.Equal(got, in) {
		t.Errorf("bytes -> %v, %v", got, err)
	}
	if _, err := NewReader([]byte{0x85, 1}).ReadBytes(); err != ErrUnexpectedEOF {
		t.Errorf("want EOF, got %v", err)
	}
}

func TestPMap(t *testing.T) {
	bits := []bool{true, false, true, true, false, false, false, false, true}
	r := NewReader(AppendPMap(nil, bits))
	pm, err := r.ReadPMap()
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range bits {
		if got := pm.Next(); got != want {
			t.Errorf("bit %d = %v", i, got)
		}
	}
	if pm.Next() {
		t.Error("bit past end should be zero")
	}
	if got := AppendPMap(nil, []bool{false, false}); !bytes.Equal(got, []byte{0x80}) {
		t.Errorf("empty pmap = %x", got)
	}
}

func TestDecodeNoAllocs(t *testing.T) {
	buf := AppendInt64(AppendUint64(nil, 942755), -42)
	r := NewReader(nil)
	allocs := testing.AllocsPerRun(100, func() {
		r.Reset(buf)
		r.ReadUint64()
		r.ReadInt64()
	})
	if allocs != 0 {
		t.Errorf("allocs = %v", allocs)
	}
}
