// Package ops implements FAST 1.1 field operators (constant, default, copy,
// increment, delta, tail) on top of the stop-bit primitives in codec.
package ops

import (
	"errors"
	"fmt"

	"github.com/JVEngine/quickfixg/fast/codec"
)

type Op uint8

const (
	None Op = iota
	Constant
	Default
	Copy
	Increment
	Delta
	Tail
)

var (
	ErrMissingValue   = errors.New("fast: mandatory field has no value (ERR D5/D6)")
	ErrBadSubtraction = errors.New("fast: delta subtraction length exceeds base value (ERR D7)")
	ErrBadExponent    = errors.New("fast: decimal exponent out of range (ERR R1)")
	ErrBadOperator    = errors.New("fast: operator not valid for this field type")
)

type state uint8

const (
	undefined state = iota
	empty
	assigned
)

// Integer is the set of integer field types.
type Integer interface{ ~int64 | ~uint64 }

// IntSlot is a dictionary entry for an integer field.
type IntSlot[T Integer] struct {
	st state
	v  T
}

// StrSlot is a dictionary entry for an ASCII string field.
type StrSlot struct {
	st state
	v  string
}

// Reset marks the entry undefined (dictionary reset).
func (s *IntSlot[T]) Reset() { s.st = undefined }
func (s *StrSlot) Reset()    { s.st = undefined }

// Spec describes one field instruction.
type Spec[T any] struct {
	Op         Op
	Optional   bool
	HasInitial bool
	Initial    T
}

// IntCodec binds the primitive readers for one integer type.
type IntCodec[T Integer] struct {
	read     func(*codec.Reader) (T, error)
	readNull func(*codec.Reader) (T, bool, error)
}

var (
	Int64Codec = IntCodec[int64]{
		read:     (*codec.Reader).ReadInt64,
		readNull: (*codec.Reader).ReadNullableInt64,
	}
	Uint64Codec = IntCodec[uint64]{
		read:     (*codec.Reader).ReadUint64,
		readNull: (*codec.Reader).ReadNullableUint64,
	}
)

func (c IntCodec[T]) value(r *codec.Reader, optional bool) (T, bool, error) {
	if optional {
		return c.readNull(r)
	}
	v, err := c.read(r)
	return v, err == nil, err
}

// Decode decodes one integer field. ok is false when an optional field is null.
func (c IntCodec[T]) Decode(r *codec.Reader, pm *codec.PMap, sp Spec[T], slot *IntSlot[T]) (v T, ok bool, err error) {
	switch sp.Op {
	case None:
		return c.value(r, sp.Optional)

	case Constant:
		if sp.Optional && !pm.Next() {
			return 0, false, nil
		}
		return sp.Initial, true, nil

	case Default:
		if pm.Next() {
			return c.value(r, sp.Optional)
		}
		if sp.HasInitial {
			return sp.Initial, true, nil
		}
		if sp.Optional {
			return 0, false, nil
		}
		return 0, false, ErrMissingValue

	case Copy, Increment:
		if pm.Next() {
			v, ok, err = c.value(r, sp.Optional)
			if err != nil {
				return
			}
			slot.set(v, ok)
			return
		}
		switch slot.st {
		case assigned:
			v = slot.v
			if sp.Op == Increment {
				v++
			}
			slot.v = v
			return v, true, nil
		case undefined:
			if sp.HasInitial {
				slot.set(sp.Initial, true)
				return sp.Initial, true, nil
			}
			if !sp.Optional {
				return 0, false, ErrMissingValue
			}
			slot.set(0, false)
			return 0, false, nil
		default:
			if sp.Optional {
				return 0, false, nil
			}
			return 0, false, ErrMissingValue
		}

	case Delta:
		d, ok, err := Int64Codec.value(r, sp.Optional)
		if err != nil || !ok {
			return 0, false, err
		}
		var base T
		switch {
		case slot.st == assigned:
			base = slot.v
		case slot.st == empty:
			return 0, false, ErrMissingValue
		case sp.HasInitial:
			base = sp.Initial
		}
		v = T(int64(base) + d)
		slot.set(v, true)
		return v, true, nil
	}
	return 0, false, ErrBadOperator
}

func (s *IntSlot[T]) set(v T, ok bool) {
	if ok {
		s.st, s.v = assigned, v
	} else {
		s.st = empty
	}
}

func (s *StrSlot) set(v string, ok bool) {
	if ok {
		s.st, s.v = assigned, v
	} else {
		s.st = empty
	}
}

func readStr(r *codec.Reader, optional bool) (string, bool, error) {
	if optional {
		return r.ReadNullableASCII()
	}
	v, err := r.ReadASCII()
	return v, err == nil, err
}

func readBytesStr(r *codec.Reader, optional bool) (string, bool, error) {
	if optional {
		b, ok, err := r.ReadNullableBytes()
		return string(b), ok, err
	}
	b, err := r.ReadBytes()
	return string(b), err == nil, err
}

// DecodeString decodes one ASCII string field. Supported operators: None,
// Constant, Default, Copy, Delta and Tail.
func DecodeString(r *codec.Reader, pm *codec.PMap, sp Spec[string], slot *StrSlot) (string, bool, error) {
	return decodeText(r, pm, sp, slot, readStr)
}

// DecodeBytes decodes a byte vector (or unicode string) field with the same
// operators as DecodeString. The result does not alias the input.
func DecodeBytes(r *codec.Reader, pm *codec.PMap, sp Spec[string], slot *StrSlot) (string, bool, error) {
	return decodeText(r, pm, sp, slot, readBytesStr)
}

func decodeText(r *codec.Reader, pm *codec.PMap, sp Spec[string], slot *StrSlot,
	readStr func(*codec.Reader, bool) (string, bool, error)) (string, bool, error) {
	switch sp.Op {
	case None:
		return readStr(r, sp.Optional)

	case Delta:
		sub, ok, err := Int64Codec.value(r, sp.Optional)
		if err != nil || !ok {
			return "", false, err
		}
		val, _, err := readStr(r, false)
		if err != nil {
			return "", false, err
		}
		base := ""
		switch {
		case slot.st == assigned:
			base = slot.v
		case slot.st == empty:
			return "", false, ErrMissingValue
		case sp.HasInitial:
			base = sp.Initial
		}
		// A negative subtraction length removes from the front; -1 is "-0".
		var v string
		if sub >= 0 {
			if sub > int64(len(base)) {
				return "", false, fmt.Errorf("%w: %d > %d", ErrBadSubtraction, sub, len(base))
			}
			v = base[:len(base)-int(sub)] + val
		} else {
			n := -sub - 1
			if n > int64(len(base)) {
				return "", false, fmt.Errorf("%w: %d > %d", ErrBadSubtraction, n, len(base))
			}
			v = val + base[n:]
		}
		slot.set(v, true)
		return v, true, nil

	case Constant:
		if sp.Optional && !pm.Next() {
			return "", false, nil
		}
		return sp.Initial, true, nil

	case Default:
		if pm.Next() {
			return readStr(r, sp.Optional)
		}
		if sp.HasInitial {
			return sp.Initial, true, nil
		}
		if sp.Optional {
			return "", false, nil
		}
		return "", false, ErrMissingValue

	case Copy, Tail:
		if pm.Next() {
			v, ok, err := readStr(r, sp.Optional)
			if err != nil || !ok {
				if err == nil {
					slot.set("", false)
				}
				return "", false, err
			}
			if sp.Op == Tail {
				v = applyTail(slot, sp, v)
			}
			slot.set(v, true)
			return v, true, nil
		}
		switch slot.st {
		case assigned:
			return slot.v, true, nil
		case undefined:
			if sp.HasInitial {
				slot.set(sp.Initial, true)
				return sp.Initial, true, nil
			}
			if !sp.Optional {
				return "", false, ErrMissingValue
			}
			slot.set("", false)
			return "", false, nil
		default:
			if sp.Optional {
				return "", false, nil
			}
			return "", false, ErrMissingValue
		}
	}
	return "", false, ErrBadOperator
}

// applyTail replaces the last len(tail) bytes of the base value; the base is
// the previous value, else the initial value, else empty.
func applyTail(slot *StrSlot, sp Spec[string], tail string) string {
	base := ""
	switch {
	case slot.st == assigned:
		base = slot.v
	case slot.st != empty && sp.HasInitial:
		base = sp.Initial
	}
	if len(tail) > len(base) {
		return tail
	}
	return base[:len(base)-len(tail)] + tail
}
