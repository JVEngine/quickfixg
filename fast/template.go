// Package fast loads FAST 1.1 templates and decodes messages with them.
package fast

import (
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/JVEngine/quickfixg/fast/ops"
)

type Kind uint8

const (
	Int32 Kind = iota
	Uint32
	Int64
	Uint64
	ASCII
	Unicode
	ByteVector
	Group
	Sequence
	Decimal
)

var kinds = map[string]Kind{
	"int32": Int32, "uint32": Uint32, "int64": Int64, "uint64": Uint64,
	"string": ASCII, "bytevector": ByteVector, "group": Group, "sequence": Sequence, "decimal": Decimal,
}

// Instr is a compiled field instruction.
type Instr struct {
	Name        string
	ID          uint32
	Kind        Kind
	Op          ops.Op
	Optional    bool
	HasInitial  bool
	Initial     string
	Slot        int     // index into the decoder's dictionary for the field's type
	Length      *Instr  // sequences only
	Children    []Instr // groups and sequences
	ExpI, MantI *Instr  // decimals with separate exponent/mantissa operators
	needsPMap   bool
}

// Template is a compiled template.
type Template struct {
	Name   string
	ID     uint32
	Fields []Instr
	// Reset is the FAST reset="yes" attribute: all dictionaries are cleared
	// before the message is processed.
	Reset bool
}

type xnode struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Nodes   []xnode    `xml:",any"`
}

func (n *xnode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

type compiler struct {
	slots int
	named map[string]*xnode
	depth int

	dict  string // inherited dictionary attribute: "", global, template, type or a name
	tpl   string // current template name
	typ   string // current application type (typeRef)
	slotM map[string]int
}

// slot returns the dictionary entry index for key in the dictionary scope
// currently in effect. Fields sharing (dictionary, key) share state.
func (c *compiler) slot(dict, key string) int {
	switch dict {
	case "", "global":
		dict = "global"
	case "template":
		dict = "template:" + c.tpl
	case "type":
		dict = "type:" + c.typ
	default:
		dict = "user:" + dict
	}
	k := dict + "\x00" + key
	if i, ok := c.slotM[k]; ok {
		return i
	}
	c.slotM[k] = c.slots
	c.slots++
	return c.slotM[k]
}

// ParseTemplates reads a <templates> document.
func ParseTemplates(r io.Reader) (map[uint32]*Template, error) {
	var root xnode
	if err := xml.NewDecoder(r).Decode(&root); err != nil {
		return nil, err
	}
	c := &compiler{named: map[string]*xnode{}, slotM: map[string]int{}}
	for i := range root.Nodes {
		if n := &root.Nodes[i]; n.XMLName.Local == "template" {
			c.named[n.attr("name")] = n
		}
	}
	out := map[uint32]*Template{}
	for i := range root.Nodes {
		n := &root.Nodes[i]
		if n.XMLName.Local != "template" {
			continue
		}
		if n.attr("id") == "" {
			continue // only referenced via templateRef
		}
		id, err := strconv.ParseUint(n.attr("id"), 10, 32)
		if err != nil {
			return nil, fmt.Errorf("template %q: bad id: %w", n.attr("name"), err)
		}
		c.dict, c.tpl, c.typ = n.attr("dictionary"), n.attr("name"), "any"
		fields, err := c.compileAll(n.Nodes)
		if err != nil {
			return nil, fmt.Errorf("template %q: %w", n.attr("name"), err)
		}
		out[uint32(id)] = &Template{Name: n.attr("name"), ID: uint32(id), Fields: fields, Reset: n.attr("reset") == "yes"}
	}
	return out, nil
}

func (c *compiler) compileAll(nodes []xnode) ([]Instr, error) {
	var out []Instr
	for i := range nodes {
		switch nodes[i].XMLName.Local {
		case "typeRef":
			c.typ = nodes[i].attr("name")
			continue
		case "templateRef":
			name := nodes[i].attr("name")
			ref, ok := c.named[name]
			if !ok {
				return nil, fmt.Errorf("templateRef %q: unknown template (dynamic refs unsupported)", name)
			}
			if c.depth++; c.depth > 32 {
				return nil, fmt.Errorf("templateRef %q: recursive reference", name)
			}
			// The referenced template's own dictionary is ignored; its
			// fields live in the referencing scope.
			savedTyp := c.typ
			inl, err := c.compileAll(ref.Nodes)
			c.typ = savedTyp
			c.depth--
			if err != nil {
				return nil, err
			}
			out = append(out, inl...)
			continue
		}
		in, err := c.compile(&nodes[i])
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

func (c *compiler) compile(n *xnode) (Instr, error) {
	kind, ok := kinds[strings.ToLower(n.XMLName.Local)]
	if !ok {
		return Instr{}, fmt.Errorf("unsupported instruction <%s>", n.XMLName.Local)
	}
	in := Instr{Name: n.attr("name"), Kind: kind, Optional: n.attr("presence") == "optional"}
	savedDict, key := c.dict, in.Name
	fdict := ""
	defer func() { c.dict = savedDict }()
	if d := n.attr("dictionary"); d != "" {
		c.dict = d
	}
	fdict = c.dict
	if v := n.attr("id"); v != "" {
		id, _ := strconv.ParseUint(v, 10, 32)
		in.ID = uint32(id)
	}
	if kind == ASCII && n.attr("charset") == "unicode" {
		in.Kind = Unicode
	}
	var rest []xnode
	for i := range n.Nodes {
		ch := &n.Nodes[i]
		switch ch.XMLName.Local {
		case "constant", "default", "copy", "increment", "delta", "tail":
			in.Op = map[string]ops.Op{"constant": ops.Constant, "default": ops.Default, "copy": ops.Copy,
				"increment": ops.Increment, "delta": ops.Delta, "tail": ops.Tail}[ch.XMLName.Local]
			if d := ch.attr("dictionary"); d != "" {
				fdict = d
			}
			if k := ch.attr("key"); k != "" {
				key = k
			}
			if hasValue(ch) {
				in.HasInitial, in.Initial = true, ch.attr("value")
			}
		case "length":
			l, err := c.compile(&xnode{XMLName: xml.Name{Local: "uint32"}, Attrs: ch.Attrs, Nodes: ch.Nodes})
			if err != nil {
				return in, err
			}
			in.Length = &l
			if in.Optional {
				in.Length.Optional = true
			}
		case "exponent", "mantissa":
			if kind != Decimal {
				return in, fmt.Errorf("field %q: <%s> only valid in decimals", in.Name, ch.XMLName.Local)
			}
			part := &xnode{XMLName: xml.Name{Local: "int64"}, Nodes: ch.Nodes,
				Attrs: append([]xml.Attr{{Name: xml.Name{Local: "name"}, Value: in.Name + "." + ch.XMLName.Local}}, ch.Attrs...)}
			p, err := c.compile(part)
			if err != nil {
				return in, err
			}
			if ch.XMLName.Local == "exponent" {
				in.ExpI = &p
			} else {
				in.MantI = &p
			}
		default:
			rest = append(rest, *ch)
		}
	}
	if in.ExpI != nil || in.MantI != nil {
		// A missing half behaves like a plain, operator-less integer.
		for _, p := range []**Instr{&in.ExpI, &in.MantI} {
			if *p == nil {
				*p = &Instr{Kind: Int64}
			}
		}
		if in.Op != ops.None {
			return in, fmt.Errorf("field %q: operator and exponent/mantissa are mutually exclusive", in.Name)
		}
	}
	in.Slot = c.slot(fdict, key)
	if kind == Group || kind == Sequence {
		kids, err := c.compileAll(rest)
		if err != nil {
			return in, err
		}
		in.Children = kids
		if kind == Sequence && in.Length == nil {
			in.Length = &Instr{Name: in.Name + "Length", Kind: Uint32, Slot: c.slot(c.dict, in.Name+"Length")}
		}
	}
	if in.Op == ops.Constant && !in.HasInitial {
		return in, fmt.Errorf("field %q: constant requires a value", in.Name)
	}
	in.needsPMap = fieldNeedsPMap(&in)
	return in, nil
}

// hasValue reports whether an operator element carries an initial value
// attribute (even an empty one).
func hasValue(n *xnode) bool {
	for _, a := range n.Attrs {
		if a.Name.Local == "value" {
			return true
		}
	}
	return false
}

// fieldNeedsPMap reports whether a scalar consumes a presence-map bit.
func fieldNeedsPMap(in *Instr) bool {
	switch in.Kind {
	case Group:
		return in.Optional
	case Sequence:
		return in.Length.needsPMap
	}
	if in.ExpI != nil {
		return in.ExpI.needsPMap || in.MantI.needsPMap
	}
	switch in.Op {
	case ops.Copy, ops.Default, ops.Increment, ops.Tail:
		return true
	case ops.Constant:
		return in.Optional
	}
	return false
}

func anyNeedsPMap(ins []Instr) bool {
	for i := range ins {
		if ins[i].needsPMap {
			return true
		}
	}
	return false
}
