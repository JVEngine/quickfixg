package fast

// Accessor resolves a top-level field name to its position in a template once,
// so reading it from decoded messages needs no name comparison. Optional
// groups and sequences that are absent are omitted from Message.Fields, which
// shifts later positions; Accessor therefore verifies the name at the cached
// position and falls back to a scan only when it differs.
type Accessor struct {
	name string
	pos  int
}

// Accessor returns an accessor for field name of template id, or false if the
// template or field does not exist.
func (d *Decoder) Accessor(templateID uint32, name string) (Accessor, bool) {
	tpl, ok := d.templates[templateID]
	if !ok {
		return Accessor{}, false
	}
	for i := range tpl.Fields {
		if tpl.Fields[i].Name == name {
			return Accessor{name: name, pos: i}, true
		}
	}
	return Accessor{}, false
}

// Get returns the field from m. ok is false if the field is absent or null.
func (a Accessor) Get(m *Message) (Value, bool) {
	if a.pos < len(m.Fields) && m.Fields[a.pos].Name == a.name {
		v := m.Fields[a.pos]
		return v, !v.Null
	}
	v, ok := m.Get(a.name)
	return v, ok && !v.Null
}

// Uint returns the field as an unsigned integer (0 if absent or null).
func (a Accessor) Uint(m *Message) uint64 {
	v, _ := a.Get(m)
	return v.U
}

// Int returns the field as a signed integer (0 if absent or null).
func (a Accessor) Int(m *Message) int64 {
	v, _ := a.Get(m)
	return v.I
}

// String returns the field as a string ("" if absent or null).
func (a Accessor) String(m *Message) string {
	v, _ := a.Get(m)
	return v.S
}

// Float returns a decimal field as a float64 (0 if absent or null). Prefer
// Get and the Exp/Mant pair when exact arithmetic matters.
func (a Accessor) Float(m *Message) float64 {
	v, ok := a.Get(m)
	if !ok {
		return 0
	}
	f := float64(v.Mant)
	for e := v.Exp; e > 0; e-- {
		f *= 10
	}
	for e := v.Exp; e < 0; e++ {
		f /= 10
	}
	return f
}
