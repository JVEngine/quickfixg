package ops

import (
	"errors"
	"testing"

	"github.com/JVEngine/quickfixg/fast/codec"
)

func pmap(bits ...bool) codec.PMap {
	pm, _ := codec.NewReader(codec.AppendPMap(nil, bits)).ReadPMap()
	return pm
}

func TestCopyInt(t *testing.T) {
	var slot IntSlot[int64]
	sp := Spec[int64]{Op: Copy}
	buf := codec.AppendInt64(nil, 42)
	r := codec.NewReader(buf)

	pm := pmap(true)
	if v, _, err := Int64Codec.Decode(r, &pm, sp, &slot); err != nil || v != 42 {
		t.Fatalf("got %d %v", v, err)
	}
	pm = pmap(false)
	if v, _, err := Int64Codec.Decode(r, &pm, sp, &slot); err != nil || v != 42 {
		t.Fatalf("copy got %d %v", v, err)
	}
}

func TestMandatoryUndefinedCopyFails(t *testing.T) {
	var slot IntSlot[int64]
	pm := pmap(false)
	_, _, err := Int64Codec.Decode(codec.NewReader(nil), &pm, Spec[int64]{Op: Copy}, &slot)
	if err != ErrMissingValue {
		t.Fatalf("err = %v", err)
	}
}

func TestIncrement(t *testing.T) {
	var slot IntSlot[uint64]
	sp := Spec[uint64]{Op: Increment, HasInitial: true, Initial: 10}
	r := codec.NewReader(nil)
	for _, want := range []uint64{10, 11, 12} {
		pm := pmap(false)
		if v, _, err := Uint64Codec.Decode(r, &pm, sp, &slot); err != nil || v != want {
			t.Fatalf("got %d %v want %d", v, err, want)
		}
	}
}

func TestDelta(t *testing.T) {
	var slot IntSlot[int64]
	sp := Spec[int64]{Op: Delta, HasInitial: true, Initial: 100}
	buf := codec.AppendInt64(codec.AppendInt64(nil, 5), -3)
	r := codec.NewReader(buf)
	pm := pmap()
	for _, want := range []int64{105, 102} {
		if v, _, err := Int64Codec.Decode(r, &pm, sp, &slot); err != nil || v != want {
			t.Fatalf("got %d %v want %d", v, err, want)
		}
	}
}

func TestOptionalConstantAndDefault(t *testing.T) {
	r := codec.NewReader(nil)
	var slot IntSlot[int64]
	pm := pmap(false)
	if _, ok, _ := Int64Codec.Decode(r, &pm, Spec[int64]{Op: Constant, Optional: true, Initial: 7}, &slot); ok {
		t.Error("optional constant with bit clear should be null")
	}
	pm = pmap(true)
	if v, ok, _ := Int64Codec.Decode(r, &pm, Spec[int64]{Op: Constant, Optional: true, Initial: 7}, &slot); !ok || v != 7 {
		t.Error("optional constant with bit set should be 7")
	}
	pm = pmap(false)
	if v, ok, _ := Int64Codec.Decode(r, &pm, Spec[int64]{Op: Default, HasInitial: true, Initial: 9}, &slot); !ok || v != 9 {
		t.Error("default should yield initial")
	}
}

func TestStringTailAndCopy(t *testing.T) {
	var slot StrSlot
	sp := Spec[string]{Op: Tail, HasInitial: true, Initial: "ABCDE"}
	r := codec.NewReader(codec.AppendASCII(codec.AppendASCII(nil, "XY"), "Z"))

	pm := pmap(true)
	if v, _, err := DecodeString(r, &pm, sp, &slot); err != nil || v != "ABCXY" {
		t.Fatalf("got %q %v", v, err)
	}
	pm = pmap(false)
	if v, _, _ := DecodeString(r, &pm, sp, &slot); v != "ABCXY" {
		t.Fatalf("unchanged got %q", v)
	}
	pm = pmap(true)
	if v, _, _ := DecodeString(r, &pm, sp, &slot); v != "ABCXZ" {
		t.Fatalf("second tail got %q", v)
	}
}

func TestStringDelta(t *testing.T) {
	cases := []struct {
		sub  int64
		val  string
		want string
	}{
		{2, "XY", "ABXY"},  // drop 2 from the end, append
		{0, "Z", "ABCDZ"},  // pure append
		{-3, "XY", "XYCD"}, // drop 2 from the front (offset by one), prepend
		{-1, "Z", "ZABCD"}, // "-0": prepend only
	}
	for _, c := range cases {
		slot := StrSlot{}
		slot.set("ABCD", true)
		r := codec.NewReader(codec.AppendASCII(codec.AppendInt64(nil, c.sub), c.val))
		pm := pmap()
		got, _, err := DecodeString(r, &pm, Spec[string]{Op: Delta}, &slot)
		if err != nil || got != c.want {
			t.Errorf("sub %d: got %q, %v want %q", c.sub, got, err, c.want)
		}
	}
	slot := StrSlot{}
	slot.set("AB", true)
	pm := pmap()
	r := codec.NewReader(codec.AppendASCII(codec.AppendInt64(nil, 5), "X"))
	if _, _, err := DecodeString(r, &pm, Spec[string]{Op: Delta}, &slot); !errors.Is(err, ErrBadSubtraction) {
		t.Errorf("err = %v", err)
	}
}

func TestBytesTail(t *testing.T) {
	var slot StrSlot
	sp := Spec[string]{Op: Tail, HasInitial: true, Initial: "\x01\x02\x03"}
	r := codec.NewReader(codec.AppendBytes(nil, []byte{9}))
	pm := pmap(true)
	if v, _, err := DecodeBytes(r, &pm, sp, &slot); err != nil || v != "\x01\x02\x09" {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestDecimalDeltaAndParts(t *testing.T) {
	var slot DecSlot
	sp := Spec[Decimal]{Op: Delta, HasInitial: true, Initial: Decimal{Exp: -2, Mant: 1000}}
	b := codec.AppendInt64(codec.AppendInt64(nil, 0), 25)
	b = codec.AppendInt64(codec.AppendInt64(b, 0), -5)
	r := codec.NewReader(b)
	pm := pmap()
	for _, want := range []int64{1025, 1020} {
		v, _, err := DecodeDecimal(r, &pm, sp, &slot)
		if err != nil || v.Exp != -2 || v.Mant != want {
			t.Fatalf("got %+v %v want mant %d", v, err, want)
		}
	}

	var es, ms IntSlot[int64]
	r = codec.NewReader(codec.AppendInt64(codec.AppendNullableInt64(nil, -3, true), 77))
	pm = pmap()
	v, ok, err := DecodeDecimalParts(r, &pm, true, Spec[int64]{}, Spec[int64]{}, &es, &ms)
	if err != nil || !ok || v.Exp != -3 || v.Mant != 77 {
		t.Fatalf("parts got %+v %v %v", v, ok, err)
	}
}
