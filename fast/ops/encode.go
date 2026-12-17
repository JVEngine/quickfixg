package ops

import (
	"errors"

	"github.com/JVEngine/quickfixg/fast/codec"
)

// ErrNotEncodable is returned when a value cannot be expressed with the
// field's operator given the current dictionary state (for example a tail
// operator asked to shrink a string).
var ErrNotEncodable = errors.New("fast: value not representable with this operator")

// Bits collects presence-map bits in field order.
type Bits []bool

func (b *Bits) Put(v bool) { *b = append(*b, v) }

// encScalar handles the operators shared by every scalar type: constant,
// default, copy and increment. write emits the (nullable when optional) value.
func encScalar[T comparable](pm *Bits, st *state, sv *T, sp Spec[T], v T, present bool,
	inc func(T) T, write func(v T, present bool)) error {
	if !present && !sp.Optional {
		return ErrMissingValue
	}
	var zero T
	set := func(v T, ok bool) {
		if ok {
			*st, *sv = assigned, v
		} else {
			*st = empty
		}
	}
	switch sp.Op {
	case Constant:
		if sp.Optional {
			pm.Put(present)
		}
	case Default:
		switch {
		case present && sp.HasInitial && v == sp.Initial, !present && !sp.HasInitial:
			pm.Put(false)
		default:
			pm.Put(true)
			write(v, present)
		}
	case Copy, Increment:
		pred, have := zero, false
		switch *st {
		case assigned:
			pred, have = *sv, true
			if sp.Op == Increment {
				pred = inc(pred)
			}
		case undefined:
			pred, have = sp.Initial, sp.HasInitial
		}
		switch {
		case have && present && v == pred:
			pm.Put(false)
			set(v, true)
		case !have && *st != assigned && !present:
			pm.Put(false)
			set(zero, false)
		default:
			pm.Put(true)
			write(v, present)
			set(v, present)
		}
	default:
		return ErrBadOperator
	}
	return nil
}

// IntEnc binds the primitive writers for one integer type.
type IntEnc[T Integer] struct {
	app  func([]byte, T) []byte
	appN func([]byte, T, bool) []byte
}

var (
	Int64Enc = IntEnc[int64]{
		app:  codec.AppendInt64,
		appN: codec.AppendNullableInt64,
	}
	Uint64Enc = IntEnc[uint64]{
		app:  codec.AppendUint64,
		appN: codec.AppendNullableUint64,
	}
)

func (c IntEnc[T]) value(dst []byte, optional bool, v T, present bool) []byte {
	if optional {
		return c.appN(dst, v, present)
	}
	return c.app(dst, v)
}

// Encode is the inverse of IntCodec.Decode.
func (c IntEnc[T]) Encode(dst []byte, pm *Bits, sp Spec[T], v T, present bool, slot *IntSlot[T]) ([]byte, error) {
	switch sp.Op {
	case None:
		if !present && !sp.Optional {
			return dst, ErrMissingValue
		}
		return c.value(dst, sp.Optional, v, present), nil
	case Delta:
		if !present {
			if !sp.Optional {
				return dst, ErrMissingValue
			}
			return Int64Enc.value(dst, true, 0, false), nil
		}
		var base T
		switch {
		case slot.st == assigned:
			base = slot.v
		case slot.st == empty:
			return dst, ErrMissingValue
		case sp.HasInitial:
			base = sp.Initial
		}
		slot.set(v, true)
		return Int64Enc.value(dst, sp.Optional, int64(v)-int64(base), true), nil
	}
	err := encScalar(pm, &slot.st, &slot.v, sp, v, present,
		func(x T) T { return x + 1 },
		func(x T, ok bool) { dst = c.value(dst, sp.Optional, x, ok) })
	return dst, err
}

// TextWriter writes a string-like value; ASCIIWriter and BytesWriter are the two forms.
type TextWriter func(dst []byte, s string, optional, present bool) []byte

func ASCIIWriter(dst []byte, s string, optional, present bool) []byte {
	if optional {
		return codec.AppendNullableASCII(dst, s, present)
	}
	return codec.AppendASCII(dst, s)
}

func BytesWriter(dst []byte, s string, optional, present bool) []byte {
	if optional {
		return codec.AppendNullableBytes(dst, []byte(s), present)
	}
	return codec.AppendBytes(dst, []byte(s))
}

func commonPrefix(a, b string) int {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

// EncodeText is the inverse of DecodeString/DecodeBytes.
func EncodeText(dst []byte, pm *Bits, sp Spec[string], v string, present bool, slot *StrSlot, w TextWriter) ([]byte, error) {
	switch sp.Op {
	case None:
		if !present && !sp.Optional {
			return dst, ErrMissingValue
		}
		return w(dst, v, sp.Optional, present), nil

	case Delta:
		if !present {
			if !sp.Optional {
				return dst, ErrMissingValue
			}
			return Int64Enc.value(dst, true, 0, false), nil
		}
		base := ""
		switch {
		case slot.st == assigned:
			base = slot.v
		case slot.st == empty:
			return dst, ErrMissingValue
		case sp.HasInitial:
			base = sp.Initial
		}
		p := commonPrefix(base, v)
		dst = Int64Enc.value(dst, sp.Optional, int64(len(base)-p), true)
		slot.set(v, true)
		return w(dst, v[p:], false, true), nil

	case Tail:
		if !present && !sp.Optional {
			return dst, ErrMissingValue
		}
		base, have := "", false
		switch slot.st {
		case assigned:
			base, have = slot.v, true
		case undefined:
			if sp.HasInitial {
				base, have = sp.Initial, true
			}
		}
		switch {
		case have && present && v == base:
			pm.Put(false)
			slot.set(v, true)
		case !present && ((slot.st == undefined && !sp.HasInitial) || slot.st == empty):
			pm.Put(false)
			slot.set("", false)
		case !present:
			pm.Put(true)
			dst = w(dst, "", sp.Optional, false)
			slot.set("", false)
		default:
			// The tail replaces the last len(tail) bytes, so the length must be preserved.
			if len(v) < len(base) {
				return dst, ErrNotEncodable
			}
			t := v
			if len(v) == len(base) {
				t = v[commonPrefix(base, v):]
			}
			pm.Put(true)
			dst = w(dst, t, sp.Optional, true)
			slot.set(v, true)
		}
		return dst, nil
	}
	var err error
	if sp.Op == Constant || sp.Op == Default || sp.Op == Copy {
		err = encScalar(pm, &slot.st, &slot.v, sp, v, present, nil,
			func(x string, ok bool) { dst = w(dst, x, sp.Optional, ok) })
		return dst, err
	}
	return dst, ErrBadOperator
}

func appendDecimal(dst []byte, optional bool, v Decimal, present bool) []byte {
	if !present {
		return Int64Enc.value(dst, true, 0, false)
	}
	dst = Int64Enc.value(dst, optional, int64(v.Exp), true)
	return codec.AppendInt64(dst, v.Mant)
}

// EncodeDecimal is the inverse of DecodeDecimal.
func EncodeDecimal(dst []byte, pm *Bits, sp Spec[Decimal], v Decimal, present bool, slot *DecSlot) ([]byte, error) {
	if !present && !sp.Optional {
		return dst, ErrMissingValue
	}
	if present && (v.Exp < -63 || v.Exp > 63) {
		return dst, ErrBadExponent
	}
	switch sp.Op {
	case None:
		return appendDecimal(dst, sp.Optional, v, present), nil
	case Delta:
		if !present {
			return Int64Enc.value(dst, true, 0, false), nil
		}
		var base Decimal
		switch {
		case slot.st == assigned:
			base = slot.v
		case slot.st == empty:
			return dst, ErrMissingValue
		case sp.HasInitial:
			base = sp.Initial
		}
		dst = Int64Enc.value(dst, sp.Optional, int64(v.Exp)-int64(base.Exp), true)
		slot.set(v, true)
		return codec.AppendInt64(dst, v.Mant-base.Mant), nil
	}
	err := encScalar(pm, &slot.st, &slot.v, sp, v, present, nil,
		func(x Decimal, ok bool) { dst = appendDecimal(dst, sp.Optional, x, ok) })
	return dst, err
}

// EncodeDecimalParts is the inverse of DecodeDecimalParts.
func EncodeDecimalParts(dst []byte, pm *Bits, optional bool, exp, mant Spec[int64],
	v Decimal, present bool, eslot, mslot *IntSlot[int64]) ([]byte, error) {
	exp.Optional, mant.Optional = optional, false
	if present && (v.Exp < -63 || v.Exp > 63) {
		return dst, ErrBadExponent
	}
	dst, err := Int64Enc.Encode(dst, pm, exp, int64(v.Exp), present, eslot)
	if err != nil || !present {
		return dst, err
	}
	return Int64Enc.Encode(dst, pm, mant, v.Mant, true, mslot)
}
