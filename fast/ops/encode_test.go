package ops

import (
	"testing"

	"github.com/JVEngine/quickfixg/fast/codec"
)

func TestEncodeTextRoundTrip(t *testing.T) {
	for _, op := range []Op{None, Copy, Delta, Tail} {
		for _, opt := range []bool{false, true} {
			sp := Spec[string]{Op: op, Optional: opt}
			var es, ds StrSlot
			vals := []string{"ABC", "ABC", "ABD", "XYZ", "XYZ"}
			if op == Delta {
				vals = []string{"ABC", "ABD", "AB", "ABXYZ", "Q", "ABXYZ"}
			}
			for i, want := range vals {
				var pm Bits
				buf, err := EncodeText(nil, &pm, sp, want, true, &es, ASCIIWriter)
				if err != nil {
					t.Fatalf("op %d opt %v #%d: %v", op, opt, i, err)
				}
				buf = append(codec.AppendPMap(nil, pm), buf...)
				var r codec.Reader
				r.Reset(buf)
				dpm, _ := r.ReadPMap()
				got, ok, err := DecodeString(&r, &dpm, sp, &ds)
				if err != nil || !ok || got != want {
					t.Fatalf("op %d opt %v #%d: got %q ok=%v err=%v want %q", op, opt, i, got, ok, err, want)
				}
			}
		}
	}
}

func TestEncodeTailCannotShrink(t *testing.T) {
	sp := Spec[string]{Op: Tail}
	var s StrSlot
	var pm Bits
	if _, err := EncodeText(nil, &pm, sp, "ABC", true, &s, ASCIIWriter); err != nil {
		t.Fatal(err)
	}
	if _, err := EncodeText(nil, &pm, sp, "AB", true, &s, ASCIIWriter); err != ErrNotEncodable {
		t.Fatalf("got %v", err)
	}
}

func TestEncodeDecimalRoundTrip(t *testing.T) {
	for _, op := range []Op{None, Copy, Delta} {
		for _, opt := range []bool{false, true} {
			sp := Spec[Decimal]{Op: op, Optional: opt}
			var es, ds DecSlot
			for i, want := range []Decimal{{-2, 1050}, {-2, 1050}, {-3, 99}, {1, -5}} {
				var pm Bits
				buf, err := EncodeDecimal(nil, &pm, sp, want, true, &es)
				if err != nil {
					t.Fatal(err)
				}
				buf = append(codec.AppendPMap(nil, pm), buf...)
				var r codec.Reader
				r.Reset(buf)
				dpm, _ := r.ReadPMap()
				got, ok, err := DecodeDecimal(&r, &dpm, sp, &ds)
				if err != nil || !ok || got != want {
					t.Fatalf("op %d opt %v #%d: got %+v err=%v want %+v", op, opt, i, got, err, want)
				}
			}
		}
	}
}
