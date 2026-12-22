package fast

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/JVEngine/quickfixg/fast/codec"
	"github.com/JVEngine/quickfixg/fast/ops"
)

// Value is one decoded field. Null is set for absent optional fields.
type Value struct {
	Name string
	Kind Kind
	Null bool
	I    int64
	U    uint64
	S    string
	B    []byte // aliases the input buffer
	Exp  int64  // decimal: value = Mant * 10^Exp
	Mant int64
	Seq  [][]Value // sequence entries
	Grp  []Value   // group contents
}

// Message is a decoded message.
type Message struct {
	TemplateID uint32
	Template   string
	Fields     []Value

	// Group and sequence storage is recycled across Decode calls, so the
	// contents of a Message are only valid until the next Decode into it.
	arena arena
}

type arena struct {
	vals [][]Value
	nv   int
	seqs [][][]Value
	ns   int
}

func (a *arena) reset() { a.nv, a.ns = 0, 0 }

func (a *arena) takeVals() (int, []Value) {
	if a.nv < len(a.vals) {
		a.nv++
		return a.nv - 1, a.vals[a.nv-1][:0]
	}
	a.vals = append(a.vals, make([]Value, 0, 8))
	a.nv++
	return a.nv - 1, a.vals[a.nv-1]
}

func (a *arena) takeSeq() (int, [][]Value) {
	if a.ns < len(a.seqs) {
		a.ns++
		return a.ns - 1, a.seqs[a.ns-1][:0]
	}
	a.seqs = append(a.seqs, make([][]Value, 0, 8))
	a.ns++
	return a.ns - 1, a.seqs[a.ns-1]
}

// Get returns the first top-level field with the given name.
func (m *Message) Get(name string) (Value, bool) {
	for _, v := range m.Fields {
		if v.Name == name {
			return v, true
		}
	}
	return Value{}, false
}

var ErrUnknownTemplate = errors.New("fast: unknown template id")

// Decoder holds dictionary state; use one per session or channel.
type Decoder struct {
	templates map[uint32]*Template
	nslots    int
	ints      []ops.IntSlot[int64]
	uints     []ops.IntSlot[uint64]
	strs      []ops.StrSlot
	decs      []ops.DecSlot
	lastTID   uint32
	hasTID    bool
	r         codec.Reader
	ar        *arena

	// Lenient tolerates mandatory copy/default fields whose dictionary entry
	// was never set (reported as Null), as happens when a capture starts
	// mid-session and the earlier messages are missing.
	Lenient bool
	missing int // lenient fallbacks used while decoding the current message
}

func slotCount(t map[uint32]*Template) int {
	n := 0
	var walk func([]Instr)
	walk = func(ins []Instr) {
		for i := range ins {
			if ins[i].Slot >= n {
				n = ins[i].Slot + 1
			}
			for _, x := range []*Instr{ins[i].Length, ins[i].ExpI, ins[i].MantI} {
				if x != nil && x.Slot >= n {
					n = x.Slot + 1
				}
			}
			walk(ins[i].Children)
		}
	}
	for _, tpl := range t {
		walk(tpl.Fields)
	}
	return n
}

func NewDecoder(t map[uint32]*Template) *Decoder {
	n := slotCount(t)
	return &Decoder{templates: t, nslots: n,
		ints: make([]ops.IntSlot[int64], n), uints: make([]ops.IntSlot[uint64], n), strs: make([]ops.StrSlot, n), decs: make([]ops.DecSlot, n)}
}

// Reset clears all dictionaries and the remembered template id.
func (d *Decoder) Reset() {
	d.resetDicts()
	d.hasTID = false
}

func (d *Decoder) resetDicts() {
	for i := 0; i < d.nslots; i++ {
		d.ints[i].Reset()
		d.uints[i].Reset()
		d.strs[i].Reset()
		d.decs[i].Reset()
	}
}

// PeekTemplate returns the template id of the message at the start of buf
// without consuming it or changing decoder state.
func (d *Decoder) PeekTemplate(buf []byte) (uint32, bool) {
	r := codec.NewReader(buf)
	pm, err := r.ReadPMap()
	if err != nil {
		return 0, false
	}
	if pm.Next() {
		tid, err := r.ReadUint64()
		return uint32(tid), err == nil
	}
	return d.lastTID, d.hasTID
}

// Decode decodes one message from buf and returns the bytes consumed.
func (d *Decoder) Decode(buf []byte, msg *Message) (int, error) {
	d.r.Reset(buf)
	d.ar = &msg.arena
	d.ar.reset()
	pm, err := d.r.ReadPMap()
	if err != nil {
		return 0, err
	}
	if pm.Next() {
		tid, err := d.r.ReadUint64()
		if err != nil {
			return 0, err
		}
		d.lastTID, d.hasTID = uint32(tid), true
	} else if !d.hasTID {
		return 0, ops.ErrMissingValue
	}
	tpl, ok := d.templates[d.lastTID]
	if !ok {
		return 0, fmt.Errorf("%w: %d", ErrUnknownTemplate, d.lastTID)
	}
	if tpl.Reset {
		d.resetDicts()
	}
	msg.TemplateID, msg.Template = tpl.ID, tpl.Name
	msg.Fields, err = d.fields(tpl.Fields, &pm, msg.Fields[:0])
	return d.r.Pos(), withTemplate(err, tpl, d.r.Pos())
}

func (d *Decoder) fields(ins []Instr, pm *codec.PMap, out []Value) ([]Value, error) {
	for i := range ins {
		in := &ins[i]
		v, err := d.field(in, pm)
		if err != nil && d.Lenient && errors.Is(err, ops.ErrMissingValue) {
			v, err = Value{Name: in.Name, Kind: in.Kind, Null: true}, nil
			d.missing++
		}
		if err != nil {
			return out, fieldErr(in.Name, err)
		}
		if v.Null && (in.Kind == Group || in.Kind == Sequence) {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

func (d *Decoder) field(in *Instr, pm *codec.PMap) (Value, error) {
	v := Value{Name: in.Name, Kind: in.Kind}
	var ok bool
	var err error
	switch in.Kind {
	case Int32, Int64:
		sp := ops.Spec[int64]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial}
		if in.HasInitial {
			if sp.Initial, err = strconv.ParseInt(in.Initial, 10, 64); err != nil {
				return v, err
			}
		}
		v.I, ok, err = ops.Int64Codec.Decode(&d.r, pm, sp, &d.ints[in.Slot])
	case Uint32, Uint64:
		sp := ops.Spec[uint64]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial}
		if in.HasInitial {
			if sp.Initial, err = strconv.ParseUint(in.Initial, 10, 64); err != nil {
				return v, err
			}
		}
		v.U, ok, err = ops.Uint64Codec.Decode(&d.r, pm, sp, &d.uints[in.Slot])
	case Decimal:
		sp := ops.Spec[ops.Decimal]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial}
		if in.HasInitial {
			if sp.Initial, err = ops.ParseDecimal(in.Initial); err != nil {
				return v, err
			}
		}
		var dv ops.Decimal
		if in.ExpI != nil {
			var es, ms ops.Spec[int64]
			if es, err = intSpec(in.ExpI); err == nil {
				ms, err = intSpec(in.MantI)
			}
			if err != nil {
				return v, err
			}
			dv, ok, err = ops.DecodeDecimalParts(&d.r, pm, in.Optional, es, ms,
				&d.ints[in.ExpI.Slot], &d.ints[in.MantI.Slot])
		} else {
			dv, ok, err = ops.DecodeDecimal(&d.r, pm, sp, &d.decs[in.Slot])
		}
		v.Exp, v.Mant = int64(dv.Exp), dv.Mant
	case ASCII:
		sp := ops.Spec[string]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial, Initial: in.Initial}
		v.S, ok, err = ops.DecodeString(&d.r, pm, sp, &d.strs[in.Slot])
	case Unicode, ByteVector:
		if in.Op == ops.None {
			if in.Optional {
				v.B, ok, err = d.r.ReadNullableBytes()
			} else {
				v.B, err = d.r.ReadBytes()
				ok = err == nil
			}
		} else {
			sp := ops.Spec[string]{Op: in.Op, Optional: in.Optional, HasInitial: in.HasInitial, Initial: in.Initial}
			var s string
			s, ok, err = ops.DecodeBytes(&d.r, pm, sp, &d.strs[in.Slot])
			v.B = []byte(s)
		}
		if in.Kind == Unicode {
			v.S = string(v.B)
		}
	case Group:
		return d.group(in, pm, v)
	case Sequence:
		return d.sequence(in, pm, v)
	}
	v.Null = !ok
	return v, err
}

func (d *Decoder) group(in *Instr, pm *codec.PMap, v Value) (Value, error) {
	if in.Optional && !pm.Next() {
		v.Null = true
		return v, nil
	}
	var err error
	v.Grp, err = d.scoped(in.Children, pm)
	return v, err
}

// scoped decodes children, reading a nested presence map when any child needs one.
func (d *Decoder) scoped(children []Instr, parent *codec.PMap) ([]Value, error) {
	pm := parent
	if anyNeedsPMap(children) {
		p, err := d.r.ReadPMap()
		if err != nil {
			return nil, err
		}
		pm = &p
	}
	idx, out := d.ar.takeVals()
	out, err := d.fields(children, pm, out)
	d.ar.vals[idx] = out
	return out, err
}

func (d *Decoder) sequence(in *Instr, pm *codec.PMap, v Value) (Value, error) {
	lv, err := d.field(in.Length, pm)
	if err != nil {
		return v, err
	}
	if lv.Null {
		v.Null = true
		return v, nil
	}
	n := lv.U
	if n > uint64(d.r.Remaining()) {
		return v, codec.ErrUnexpectedEOF
	}
	sidx, seq := d.ar.takeSeq()
	v.Seq = seq
	for ; n > 0; n-- {
		entry, err := d.scoped(in.Children, nil)
		if err != nil {
			return v, err
		}
		v.Seq = append(v.Seq, entry)
	}
	d.ar.seqs[sidx] = v.Seq
	return v, nil
}

func intSpec(in *Instr) (ops.Spec[int64], error) {
	sp := ops.Spec[int64]{Op: in.Op, HasInitial: in.HasInitial}
	var err error
	if in.HasInitial {
		sp.Initial, err = strconv.ParseInt(in.Initial, 10, 64)
	}
	return sp, err
}

// InferTemplate decodes samples (consecutive messages of one stream whose
// template id is not sent) with every message template and selects the one
// that explains them best: fewest undecodable messages, then fewest fields
// lacking dictionary state, then lowest id. Because FAST omits unchanged data
// by copying the previous message, a correct template accumulates state across
// the samples and stops needing missing values. The decoder is reset, left on
// the chosen template, and that id is returned.
func (d *Decoder) InferTemplate(samples [][]byte) (uint32, error) {
	var ids []uint32
	for id, t := range d.templates {
		if len(t.Fields) > 0 && t.Fields[0].Name == "MessageType" {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	prev := d.Lenient
	d.Lenient = true
	defer func() { d.Lenient = prev }()
	best, bestBad, bestMissing := uint32(0), -1, 0
	for _, id := range ids {
		d.Reset()
		d.lastTID, d.hasTID = id, true
		bad, missing := 0, 0
		var m Message
		for _, b := range samples {
			d.missing = 0
			if n, err := d.Decode(b, &m); err != nil || n != len(b) {
				bad++
			}
			missing += d.missing
		}
		if bestBad < 0 || bad < bestBad || (bad == bestBad && missing < bestMissing) {
			best, bestBad, bestMissing = id, bad, missing
		}
	}
	d.Reset()
	if bestBad < 0 || bestBad == len(samples) {
		return 0, fmt.Errorf("%w: no template decodes the samples", ErrUnknownTemplate)
	}
	d.lastTID, d.hasTID = best, true
	return best, nil
}
