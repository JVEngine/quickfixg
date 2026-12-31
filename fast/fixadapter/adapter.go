// Package fixadapter converts between decoded FAST messages and
// quickfix.Message, using the field ids (FIX tags) declared in the FAST
// templates.
//
// Fields without an id are skipped. Groups are flattened into the parent;
// sequences become FIX repeating groups whose count tag is the id of the
// sequence's <length>. Null and absent fields are omitted.
package fixadapter

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/JVEngine/quickfixg/fast"
	"github.com/JVEngine/quickfixg/quickfix"
)

// ToFIX converts msg, decoded with templates tpls, to a FIX message.
func ToFIX(tpls map[uint32]*fast.Template, msg *fast.Message) (*quickfix.Message, error) {
	tpl, ok := tpls[msg.TemplateID]
	if !ok {
		return nil, fmt.Errorf("%w: %d", fast.ErrUnknownTemplate, msg.TemplateID)
	}
	m := &quickfix.Message{}
	for _, f := range flatten(tpl.Fields, msg.Fields) {
		m.Add(f.Tag, f.Value)
	}
	return m, nil
}

func flatten(ins []fast.Instr, vals []fast.Value) []quickfix.Field {
	var out []quickfix.Field
	for i := range ins {
		in := &ins[i]
		v, ok := find(vals, in.Name)
		if !ok || v.Null {
			continue
		}
		switch in.Kind {
		case fast.Group:
			out = append(out, flatten(in.Children, v.Grp)...)
		case fast.Sequence:
			if in.Length == nil || in.Length.ID == 0 {
				continue
			}
			out = append(out, quickfix.Field{Tag: int(in.Length.ID), Value: strconv.Itoa(len(v.Seq))})
			for _, e := range v.Seq {
				out = append(out, flatten(in.Children, e)...)
			}
		default:
			if in.ID != 0 {
				out = append(out, quickfix.Field{Tag: int(in.ID), Value: format(v)})
			}
		}
	}
	return out
}

func find(vals []fast.Value, name string) (fast.Value, bool) {
	for _, v := range vals {
		if v.Name == name {
			return v, true
		}
	}
	return fast.Value{}, false
}

func format(v fast.Value) string {
	switch v.Kind {
	case fast.Int32, fast.Int64:
		return strconv.FormatInt(v.I, 10)
	case fast.Uint32, fast.Uint64:
		return strconv.FormatUint(v.U, 10)
	case fast.ByteVector:
		return string(v.B)
	case fast.Decimal:
		return formatDecimal(v.Mant, v.Exp)
	}
	return v.S
}

// formatDecimal renders mant*10^exp without exponent notation or float error.
func formatDecimal(mant, exp int64) string {
	if mant == 0 {
		return "0"
	}
	neg := mant < 0
	u := uint64(mant)
	if neg {
		u = -u
	}
	digits := strconv.FormatUint(u, 10)
	if exp >= 0 {
		digits += strings.Repeat("0", int(exp))
	} else {
		n := int(-exp)
		if len(digits) <= n {
			digits = strings.Repeat("0", n-len(digits)+1) + digits
		}
		digits = digits[:len(digits)-n] + "." + digits[len(digits)-n:]
	}
	if neg {
		return "-" + digits
	}
	return digits
}

// FromFIX builds a FAST message for template id from m, ready for
// fast.Encoder.Encode. Fields missing from m are left out (null).
func FromFIX(tpls map[uint32]*fast.Template, id uint32, m *quickfix.Message) (*fast.Message, error) {
	tpl, ok := tpls[id]
	if !ok {
		return nil, fmt.Errorf("%w: %d", fast.ErrUnknownTemplate, id)
	}
	fields, err := build(tpl.Fields, m.Fields())
	if err != nil {
		return nil, err
	}
	return &fast.Message{TemplateID: tpl.ID, Template: tpl.Name, Fields: fields}, nil
}

// build converts instructions against a flat run of FIX fields.
func build(ins []fast.Instr, run []quickfix.Field) ([]fast.Value, error) {
	var out []fast.Value
	for i := range ins {
		in := &ins[i]
		switch in.Kind {
		case fast.Group:
			g, err := build(in.Children, run)
			if err != nil {
				return nil, err
			}
			if len(g) > 0 {
				out = append(out, fast.Value{Name: in.Name, Kind: fast.Group, Grp: g})
			}
		case fast.Sequence:
			if in.Length == nil || in.Length.ID == 0 {
				continue
			}
			ents, err := entries(in, run)
			if err != nil {
				return nil, err
			}
			if ents != nil {
				out = append(out, fast.Value{Name: in.Name, Kind: fast.Sequence, Seq: ents})
			}
		default:
			if in.ID == 0 {
				continue
			}
			s, ok := lookup(run, int(in.ID))
			if !ok {
				continue
			}
			v, err := parse(in, s)
			if err != nil {
				return nil, fmt.Errorf("field %q (%d): %w", in.Name, in.ID, err)
			}
			out = append(out, v)
		}
	}
	return out, nil
}

func lookup(run []quickfix.Field, tag int) (string, bool) {
	for _, f := range run {
		if f.Tag == tag {
			return f.Value, true
		}
	}
	return "", false
}

// entries splits the FIX run following the count tag into one run per entry.
// An entry starts at the first tag the sequence's template declares.
func entries(in *fast.Instr, run []quickfix.Field) ([][]fast.Value, error) {
	count := int(in.Length.ID)
	start := -1
	for i, f := range run {
		if f.Tag == count {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return nil, nil
	}
	n, err := strconv.Atoi(run[start-1].Value)
	if err != nil || n < 0 {
		return nil, fmt.Errorf("group %d: bad count %q", count, run[start-1].Value)
	}
	first := firstTag(in.Children)
	if first == 0 {
		return nil, fmt.Errorf("group %d: entries have no tagged field", count)
	}
	var runs [][]quickfix.Field
	for _, f := range run[start:] {
		if f.Tag == int(first) {
			runs = append(runs, nil)
		}
		if len(runs) == 0 {
			break
		}
		runs[len(runs)-1] = append(runs[len(runs)-1], f)
	}
	if len(runs) != n {
		return nil, fmt.Errorf("group %d: count %d but %d entries", count, n, len(runs))
	}
	out := make([][]fast.Value, 0, n)
	for _, r := range runs {
		vals, err := build(in.Children, r)
		if err != nil {
			return nil, err
		}
		out = append(out, vals)
	}
	return out, nil
}

func firstTag(ins []fast.Instr) uint32 {
	for i := range ins {
		switch ins[i].Kind {
		case fast.Group:
			if t := firstTag(ins[i].Children); t != 0 {
				return t
			}
		case fast.Sequence:
			if ins[i].Length != nil && ins[i].Length.ID != 0 {
				return ins[i].Length.ID
			}
		default:
			if ins[i].ID != 0 {
				return ins[i].ID
			}
		}
	}
	return 0
}

func parse(in *fast.Instr, s string) (fast.Value, error) {
	v := fast.Value{Name: in.Name, Kind: in.Kind}
	var err error
	switch in.Kind {
	case fast.Int32, fast.Int64:
		v.I, err = strconv.ParseInt(s, 10, 64)
	case fast.Uint32, fast.Uint64:
		v.U, err = strconv.ParseUint(s, 10, 64)
	case fast.ByteVector:
		v.B = []byte(s)
	case fast.Decimal:
		v.Mant, v.Exp, err = parseDecimal(s)
	default:
		v.S = s
	}
	return v, err
}

func parseDecimal(s string) (mant, exp int64, err error) {
	whole, frac, _ := strings.Cut(s, ".")
	if strings.ContainsAny(whole+frac, "eE+") {
		return 0, 0, fmt.Errorf("bad decimal %q", s)
	}
	frac = strings.TrimRight(frac, "0")
	mant, err = strconv.ParseInt(whole+frac, 10, 64)
	return mant, -int64(len(frac)), err
}
