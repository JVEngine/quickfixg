package ops

import (
	"strconv"
	"strings"

	"github.com/JVEngine/quickfixg/fast/codec"
)

// Decimal is a scaled decimal: Mant * 10^Exp.
type Decimal struct {
	Exp  int32
	Mant int64
}

// DecSlot is a dictionary entry for a decimal field.
type DecSlot struct {
	st state
	v  Decimal
}

func (s *DecSlot) Reset() { s.st = undefined }

func (s *DecSlot) set(v Decimal, ok bool) {
	if ok {
		s.st, s.v = assigned, v
	} else {
		s.st = empty
	}
}

// ParseDecimal parses a template initial value such as "12.50" or "1e3".
func ParseDecimal(s string) (Decimal, error) {
	mant, exp := s, 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return Decimal{}, err
		}
		mant, exp = s[:i], e
	}
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		exp -= len(mant) - i - 1
		mant = mant[:i] + mant[i+1:]
	}
	m, err := strconv.ParseInt(mant, 10, 64)
	return Decimal{Exp: int32(exp), Mant: m}, err
}

func readDecimal(r *codec.Reader, optional bool) (Decimal, bool, error) {
	var e int64
	var ok bool
	var err error
	if optional {
		e, ok, err = r.ReadNullableInt64()
	} else {
		e, err = r.ReadInt64()
		ok = err == nil
	}
	if err != nil || !ok {
		return Decimal{}, false, err
	}
	if e < -63 || e > 63 {
		return Decimal{}, false, ErrBadExponent
	}
	m, err := r.ReadInt64()
	return Decimal{Exp: int32(e), Mant: m}, err == nil, err
}

// DecodeDecimalParts decodes a decimal whose exponent and mantissa carry
// their own operators. The exponent is nullable when optional is set; the
// mantissa is always mandatory.
func DecodeDecimalParts(r *codec.Reader, pm *codec.PMap, optional bool,
	exp, mant Spec[int64], eslot, mslot *IntSlot[int64]) (Decimal, bool, error) {
	exp.Optional, mant.Optional = optional, false
	e, ok, err := Int64Codec.Decode(r, pm, exp, eslot)
	if err != nil || !ok {
		return Decimal{}, false, err
	}
	if e < -63 || e > 63 {
		return Decimal{}, false, ErrBadExponent
	}
	m, _, err := Int64Codec.Decode(r, pm, mant, mslot)
	return Decimal{Exp: int32(e), Mant: m}, err == nil, err
}

// DecodeDecimal decodes a decimal with an operator applied to the whole value.
// Supported operators: None, Constant, Default, Copy, Delta.
func DecodeDecimal(r *codec.Reader, pm *codec.PMap, sp Spec[Decimal], slot *DecSlot) (Decimal, bool, error) {
	switch sp.Op {
	case None:
		return readDecimal(r, sp.Optional)
	case Constant:
		if sp.Optional && !pm.Next() {
			return Decimal{}, false, nil
		}
		return sp.Initial, true, nil
	case Default:
		if pm.Next() {
			return readDecimal(r, sp.Optional)
		}
		if sp.HasInitial {
			return sp.Initial, true, nil
		}
		if sp.Optional {
			return Decimal{}, false, nil
		}
		return Decimal{}, false, ErrMissingValue
	case Delta:
		var de int64
		var ok bool
		var err error
		if sp.Optional {
			de, ok, err = r.ReadNullableInt64()
		} else {
			de, err = r.ReadInt64()
			ok = err == nil
		}
		if err != nil || !ok {
			return Decimal{}, false, err
		}
		dm, err := r.ReadInt64()
		if err != nil {
			return Decimal{}, false, err
		}
		var base Decimal
		switch {
		case slot.st == assigned:
			base = slot.v
		case slot.st == empty:
			return Decimal{}, false, ErrMissingValue
		case sp.HasInitial:
			base = sp.Initial
		}
		v := Decimal{Exp: base.Exp + int32(de), Mant: base.Mant + dm}
		if v.Exp < -63 || v.Exp > 63 {
			return Decimal{}, false, ErrBadExponent
		}
		slot.set(v, true)
		return v, true, nil
	case Copy:
		if pm.Next() {
			v, ok, err := readDecimal(r, sp.Optional)
			if err == nil {
				slot.set(v, ok)
			}
			return v, ok, err
		}
		switch slot.st {
		case assigned:
			return slot.v, true, nil
		case undefined:
			if sp.HasInitial {
				slot.set(sp.Initial, true)
				return sp.Initial, true, nil
			}
			if sp.Optional {
				slot.set(Decimal{}, false)
				return Decimal{}, false, nil
			}
		default:
			if sp.Optional {
				return Decimal{}, false, nil
			}
		}
		return Decimal{}, false, ErrMissingValue
	}
	return Decimal{}, false, ErrBadOperator
}
