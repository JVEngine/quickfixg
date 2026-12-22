package fast

import (
	"fmt"
	"strconv"

	"github.com/JVEngine/quickfixg/fast/codec"
	"github.com/JVEngine/quickfixg/fast/ops"
)

// Encoder encodes messages with the same dictionary rules as Decoder. Use one
// Encoder per session or channel, paired with a Decoder on the receiving side.
type Encoder struct {
	templates map[uint32]*Template
	nslots    int
	ints      []ops.IntSlot[int64]
	uints     []ops.IntSlot[uint64]
	strs      []ops.StrSlot
	decs      []ops.DecSlot
	lastTID   uint32
	hasTID    bool
}

func NewEncoder(t map[uint32]*Template) *Encoder {
	n := slotCount(t)
	return &Encoder{templates: t, nslots: n,
		ints: make([]ops.IntSlot[int64], n), uints: make([]ops.IntSlot[uint64], n), strs: make([]ops.StrSlot, n), decs: make([]ops.DecSlot, n)}
}

// Reset clears all dictionaries and the remembered template id.
func (e *Encoder) Reset() {
	e.resetDicts()
	e.hasTID = false
}

func (e *Encoder) resetDicts() {
	for i := 0; i < e.nslots; i++ {
		e.ints[i].Reset()
		e.uints[i].Reset()
		e.strs[i].Reset()
		e.decs[i].Reset()
	}
}

// Encode appends the encoding of msg to dst. msg.TemplateID selects the
// template; fields are matched by name and missing fields are treated as null.
func (e *Encoder) Encode(dst []byte, msg *Message) ([]byte, error) {
	tpl, ok := e.templates[msg.TemplateID]
	if !ok {
		return dst, fmt.Errorf("%w: %d", ErrUnknownTemplate, msg.TemplateID)
	}
	if tpl.Reset {
		e.resetDicts()
	}
	var bits ops.Bits
	send := !e.hasTID || e.lastTID != tpl.ID
	bits.Put(send)
	var body []byte
	if send {
		body = codec.AppendUint64(body, uint64(tpl.ID))
	}
	body, err := e.fields(body, &bits, tpl.Fields, msg.Fields)
	if err != nil {
		return dst, withTemplate(err, tpl, 0)
	}
	e.lastTID, e.hasTID = tpl.ID, true
	return append(codec.AppendPMap(dst, bits), body...), nil
}

func lookup(vals []Value, name string) Value {
	for _, v := range vals {
		if v.Name == name {
			return v
		}
	}
	return Value{Name: name, Null: true}
}

func (e *Encoder) fields(dst []byte, pm *ops.Bits, ins []Instr, vals []Value) ([]byte, error) {
	for i := range ins {
		var err error
		dst, err = e.field(dst, pm, &ins[i], lookup(vals, ins[i].Name))
		if err != nil {
			return dst, fieldErr(ins[i].Name, err)
		}
	}
	return dst, nil
}

func (e *Encoder) field(dst []byte, pm *ops.Bits, in *Instr, v Value) ([]byte, error) {
	present := !v.Null
	var err error
	switch in.Kind {
	case Int32, Int64:
		var sp ops.Spec[int64]
		if sp, err = intSpec(in); err == nil {
			sp.Optional = in.Optional
			return ops.Int64Enc.Encode(dst, pm, sp, v.I, present, &e.ints[in.Slot])
		}
	case Uint32, Uint64:
		sp := ops.Spec[uint64]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial}
		if in.HasInitial {
			sp.Initial, err = strconv.ParseUint(in.Initial, 10, 64)
		}
		if err == nil {
			return ops.Uint64Enc.Encode(dst, pm, sp, v.U, present, &e.uints[in.Slot])
		}
	case Decimal:
		return e.decimal(dst, pm, in, v, present)
	case ASCII, Unicode, ByteVector:
		sp := ops.Spec[string]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial, Initial: in.Initial}
		w, s := ops.TextWriter(ops.ASCIIWriter), v.S
		if in.Kind != ASCII {
			w = ops.BytesWriter
			if v.B != nil {
				s = string(v.B)
			}
		}
		return ops.EncodeText(dst, pm, sp, s, present, &e.strs[in.Slot], w)
	case Group:
		return e.group(dst, pm, in, v)
	case Sequence:
		return e.sequence(dst, pm, in, v)
	}
	return dst, err
}

func (e *Encoder) decimal(dst []byte, pm *ops.Bits, in *Instr, v Value, present bool) ([]byte, error) {
	dv := ops.Decimal{Exp: int32(v.Exp), Mant: v.Mant}
	if in.ExpI != nil {
		es, err := intSpec(in.ExpI)
		if err != nil {
			return dst, err
		}
		ms, err := intSpec(in.MantI)
		if err != nil {
			return dst, err
		}
		return ops.EncodeDecimalParts(dst, pm, in.Optional, es, ms, dv, present,
			&e.ints[in.ExpI.Slot], &e.ints[in.MantI.Slot])
	}
	sp := ops.Spec[ops.Decimal]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial}
	if in.HasInitial {
		var err error
		if sp.Initial, err = ops.ParseDecimal(in.Initial); err != nil {
			return dst, err
		}
	}
	return ops.EncodeDecimal(dst, pm, sp, dv, present, &e.decs[in.Slot])
}

func (e *Encoder) group(dst []byte, pm *ops.Bits, in *Instr, v Value) ([]byte, error) {
	if in.Optional {
		pm.Put(!v.Null)
		if v.Null {
			return dst, nil
		}
	}
	return e.scoped(dst, pm, in.Children, v.Grp)
}

// scoped encodes children, emitting a nested presence map when any child needs one.
func (e *Encoder) scoped(dst []byte, parent *ops.Bits, children []Instr, vals []Value) ([]byte, error) {
	if !anyNeedsPMap(children) {
		return e.fields(dst, parent, children, vals)
	}
	var bits ops.Bits
	body, err := e.fields(nil, &bits, children, vals)
	if err != nil {
		return dst, err
	}
	return append(codec.AppendPMap(dst, bits), body...), nil
}

func (e *Encoder) sequence(dst []byte, pm *ops.Bits, in *Instr, v Value) ([]byte, error) {
	lv := Value{Name: in.Length.Name, Null: v.Null, U: uint64(len(v.Seq))}
	dst, err := e.field(dst, pm, in.Length, lv)
	if err != nil || v.Null {
		return dst, err
	}
	for _, entry := range v.Seq {
		if dst, err = e.scoped(dst, nil, in.Children, entry); err != nil {
			return dst, err
		}
	}
	return dst, nil
}
