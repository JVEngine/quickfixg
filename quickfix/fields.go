package quickfix

import (
	"fmt"
	"strconv"
	"time"
)

// Typed accessors mirroring QuickFIX/J's Field subclasses (IntField, BooleanField, ...).

// SetBool sets a Y/N field.
func (m *Message) SetBool(tag int, v bool) *Message {
	if v {
		return m.Set(tag, "Y")
	}
	return m.Set(tag, "N")
}

// GetBool reads a Y/N field.
func (m *Message) GetBool(tag int) (bool, error) {
	v, ok := m.Get(tag)
	if !ok {
		return false, fmt.Errorf("field %d not found", tag)
	}
	switch v {
	case "Y":
		return true, nil
	case "N":
		return false, nil
	}
	return false, fmt.Errorf("field %d: invalid boolean %q", tag, v)
}

// SetFloat sets a decimal field using the shortest exact representation (never exponent form).
func (m *Message) SetFloat(tag int, v float64) *Message {
	return m.Set(tag, strconv.FormatFloat(v, 'f', -1, 64))
}

// SetFloatPrec sets a decimal field with a fixed number of decimal places.
func (m *Message) SetFloatPrec(tag int, v float64, prec int) *Message {
	return m.Set(tag, strconv.FormatFloat(v, 'f', prec, 64))
}

// GetFloat reads a decimal field.
func (m *Message) GetFloat(tag int) (float64, error) {
	v, ok := m.Get(tag)
	if !ok {
		return 0, fmt.Errorf("field %d not found", tag)
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, fmt.Errorf("field %d: invalid decimal %q", tag, v)
	}
	return f, nil
}

// SetTime sets a UTCTimestamp field with millisecond precision.
func (m *Message) SetTime(tag int, t time.Time) *Message { return m.Set(tag, UTCTimestamp(t)) }

// GetTime reads a UTCTimestamp field (with or without fractional seconds).
func (m *Message) GetTime(tag int) (time.Time, error) {
	v, ok := m.Get(tag)
	if !ok {
		return time.Time{}, fmt.Errorf("field %d not found", tag)
	}
	for _, l := range []string{"20060102-15:04:05.000000000", "20060102-15:04:05"} {
		if t, err := time.Parse(l, v); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("field %d: invalid UTCTimestamp %q", tag, v)
}

// GetChar reads a single-character field.
func (m *Message) GetChar(tag int) (byte, error) {
	v, ok := m.Get(tag)
	if !ok {
		return 0, fmt.Errorf("field %d not found", tag)
	}
	if len(v) != 1 {
		return 0, fmt.Errorf("field %d: invalid char %q", tag, v)
	}
	return v[0], nil
}

// Group returns the entries of a repeating group identified by its count tag.
// delim is the first tag of each entry. Entries contain the fields up to the next delimiter.
func (m *Message) Group(countTag, delim int) [][]Field {
	var out [][]Field
	in := false
	var cur []Field
	for _, f := range m.fields {
		if !in {
			in = f.Tag == countTag
			continue
		}
		if f.Tag == delim {
			if cur != nil {
				out = append(out, cur)
			}
			cur = []Field{f}
			continue
		}
		if cur == nil {
			break
		}
		cur = append(cur, f)
	}
	if cur != nil {
		out = append(out, cur)
	}
	return out
}

// AddGroup appends a repeating group: the count field followed by each entry's fields.
func (m *Message) AddGroup(countTag int, entries ...[]Field) *Message {
	m.SetInt(countTag, len(entries))
	for _, e := range entries {
		m.fields = append(m.fields, e...)
	}
	return m
}
