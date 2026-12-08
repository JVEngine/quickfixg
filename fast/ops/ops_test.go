package ops

import (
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
