package fast

import (
	"strings"
	"testing"
)

func TestDecodeAllSplitsPackedMessages(t *testing.T) {
	tpls := loadMillennium(t)
	var packed []byte
	var want []uint32
	ref := NewDecoder(tpls)
	for _, m := range loadCapture(t) {
		if m.ch != "1" || len(want) == 5 {
			continue
		}
		var x Message
		if _, err := ref.Decode(m.b, &x); err != nil {
			t.Fatal(err)
		}
		want = append(want, x.TemplateID)
		packed = append(packed, m.b...)
	}
	var msg Message
	i := 0
	got, err := NewDecoder(tpls).DecodeAll(packed, &msg, func(m *Message) error {
		if m.TemplateID != want[i] {
			t.Errorf("msg %d: template %d want %d", i, m.TemplateID, want[i])
		}
		i++
		return nil
	})
	if err != nil || got != len(want) {
		t.Fatalf("DecodeAll = %d, %v; want %d", got, err, len(want))
	}
}

func TestChannelDetectsGaps(t *testing.T) {
	tpls := loadMillennium(t)
	enc := NewEncoder(tpls)
	ch := NewChannel(tpls)
	var gaps []Gap
	ch.OnGap = func(g Gap) { gaps = append(gaps, g) }
	send := func(seq uint64) {
		t.Helper()
		m := Message{TemplateID: 20, Fields: []Value{
			{Name: "MessageType", Kind: ASCII, S: "X"},
			{Name: "SendingTime", Kind: ASCII, S: "20260101-00:00:00.000000"},
			{Name: "AppID", Kind: ASCII, S: "1"},
			{Name: "ApplSeqNum", Kind: Uint32, U: seq},
			{Name: "IncRefMDEntries", Kind: Sequence},
		}}
		b, err := enc.Encode(nil, &m)
		if err != nil {
			t.Fatal(err)
		}
		var out Message
		if err := ch.Handle(b, &out); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []uint64{10, 11, 12, 15, 16, 5} {
		send(s)
	}
	want := []Gap{{13, 15}, {17, 5}}
	if len(gaps) != 2 || gaps[0] != want[0] || gaps[1] != want[1] || ch.Gaps() != 2 {
		t.Fatalf("gaps = %+v", gaps)
	}
	if gaps[0].Missing() != 2 || gaps[1].Missing() != 0 {
		t.Fatal("Missing")
	}
}

func TestTemplateResetAttribute(t *testing.T) {
	const xml = `<templates xmlns="http://www.fixprotocol.org/ns/fast/td/1.1">
<template name="A" id="1" reset="yes"><uInt32 name="X"><copy/></uInt32></template>
<template name="B" id="2"><uInt32 name="X"><copy/></uInt32></template></templates>`
	tpls, err := ParseTemplates(strings.NewReader(xml))
	if err != nil {
		t.Fatal(err)
	}
	if !tpls[1].Reset || tpls[2].Reset {
		t.Fatal("reset attribute not parsed")
	}
	enc := NewEncoder(tpls)
	var wire [][]byte
	for _, id := range []uint32{2, 2, 1, 1} {
		b, err := enc.Encode(nil, &Message{TemplateID: id, Fields: []Value{{Name: "X", Kind: Uint32, U: 7}}})
		if err != nil {
			t.Fatal(err)
		}
		wire = append(wire, b)
	}
	// The A messages reset the dictionary, so a fresh decoder starting at the
	// first A message must decode both of them.
	d := NewDecoder(tpls)
	var m Message
	for _, b := range wire[2:] {
		if _, err := d.Decode(b, &m); err != nil {
			t.Fatal(err)
		}
		if v, _ := m.Get("X"); v.U != 7 {
			t.Fatalf("X = %d", v.U)
		}
	}
	id, ok := d.PeekTemplate(wire[3])
	if !ok || id != 1 {
		t.Fatalf("peek = %d %v", id, ok)
	}
}
