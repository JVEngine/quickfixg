package fast

import (
	"errors"
	"testing"
)

func TestAccessorOnCapture(t *testing.T) {
	tpls := loadMillennium(t)
	d := NewDecoder(tpls)
	seq, ok := d.Accessor(20, "ApplSeqNum")
	if !ok {
		t.Fatal("ApplSeqNum not found")
	}
	if _, ok := d.Accessor(20, "Nope"); ok {
		t.Fatal("unexpected field")
	}
	if _, ok := d.Accessor(9999, "AppID"); ok {
		t.Fatal("unexpected template")
	}
	checked := 0
	var m Message
	for _, c := range loadCapture(t) {
		if _, err := d.Decode(c.b, &m); err != nil {
			continue // shared decoder across channels; only use messages that decode
		}
		if m.TemplateID != 20 {
			continue
		}
		want, _ := m.Get("ApplSeqNum")
		if got := seq.Uint(&m); got != want.U {
			t.Fatalf("Uint = %d, want %d", got, want.U)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no MDIncrementalRefresh decoded")
	}
}

func TestAccessorValues(t *testing.T) {
	m := &Message{Fields: []Value{
		{Name: "S", Kind: ASCII, S: "abc"},
		{Name: "P", Kind: Decimal, Mant: 32795, Exp: -1},
		{Name: "N", Kind: Uint32, Null: true},
		{Name: "I", Kind: Int32, I: -7},
	}}
	if got := (Accessor{"S", 0}).String(m); got != "abc" {
		t.Fatal(got)
	}
	if got := (Accessor{"P", 1}).Float(m); got < 3279.49 || got > 3279.51 {
		t.Fatal(got)
	}
	if _, ok := (Accessor{"N", 2}).Get(m); ok {
		t.Fatal("null reported present")
	}
	// A stale position (an earlier optional group was omitted) falls back to a scan.
	if got := (Accessor{"I", 0}).Int(m); got != -7 {
		t.Fatal(got)
	}
}

func TestErrorContext(t *testing.T) {
	d := NewDecoder(loadMillennium(t))
	var m Message
	for _, c := range loadCapture(t) {
		if _, err := d.Decode(c.b[:len(c.b)-1], &m); err != nil {
			var fe *Error
			if !errors.As(err, &fe) || fe.Template == "" && fe.Err == nil {
				t.Fatalf("not a *Error: %v", err)
			}
			if fe.Template != "" && len(fe.Path) == 0 {
				t.Fatalf("missing path: %v", err)
			}
			return
		}
	}
	t.Skip("no truncated capture failed")
}
