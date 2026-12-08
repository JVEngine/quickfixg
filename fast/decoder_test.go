package fast

import (
	"strings"
	"testing"

	"github.com/JVEngine/quickfixg/fast/codec"
)

const tpl = `<templates xmlns="http://www.fixprotocol.org/ns/fast/td/1.1">
 <template name="Quote" id="7">
  <uint32 name="Seq" id="1"><increment/></uint32>
  <string name="Sym" id="2"><copy/></string>
  <int64 name="Px" id="3" presence="optional"/>
  <uint32 name="Ver"><constant value="2"/></uint32>
  <sequence name="Legs">
   <length name="NoLegs"/>
   <string name="Leg"/>
   <uint32 name="Qty"><default value="100"/></uint32>
  </sequence>
 </template>
</templates>`

func TestDecodeMessage(t *testing.T) {
	tpls, err := ParseTemplates(strings.NewReader(tpl))
	if err != nil {
		t.Fatal(err)
	}
	d := NewDecoder(tpls)

	// pmap: tid, Seq, Sym present.
	b := codec.AppendPMap(nil, []bool{true, true, true})
	b = codec.AppendUint64(b, 7)
	b = codec.AppendUint64(b, 10)
	b = codec.AppendASCII(b, "EURUSD")
	b = codec.AppendNullableInt64(b, 12345, true)
	b = codec.AppendUint64(b, 2) // 2 legs
	b = codec.AppendPMap(b, []bool{false})
	b = codec.AppendASCII(b, "A")
	b = codec.AppendPMap(b, []bool{true})
	b = codec.AppendASCII(b, "B")
	b = codec.AppendUint64(b, 5)

	var m Message
	n, err := d.Decode(b, &m)
	if err != nil || n != len(b) {
		t.Fatalf("n=%d/%d err=%v", n, len(b), err)
	}
	if v, _ := m.Get("Seq"); v.U != 10 {
		t.Errorf("Seq=%d", v.U)
	}
	if v, _ := m.Get("Sym"); v.S != "EURUSD" {
		t.Errorf("Sym=%q", v.S)
	}
	if v, _ := m.Get("Px"); v.I != 12345 || v.Null {
		t.Errorf("Px=%+v", v)
	}
	if v, _ := m.Get("Ver"); v.U != 2 {
		t.Errorf("Ver=%d", v.U)
	}
	legs, _ := m.Get("Legs")
	if len(legs.Seq) != 2 || legs.Seq[0][1].U != 100 || legs.Seq[1][1].U != 5 || legs.Seq[1][0].S != "B" {
		t.Errorf("legs=%+v", legs.Seq)
	}

	// Second message: template id, Seq (increment) and Sym (copy) elided.
	b = codec.AppendPMap(nil, []bool{false, false, false})
	b = codec.AppendNullableInt64(b, 0, false)
	b = codec.AppendUint64(b, 0)
	if _, err := d.Decode(b, &m); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("Seq"); v.U != 11 {
		t.Errorf("Seq=%d want 11", v.U)
	}
	if v, _ := m.Get("Sym"); v.S != "EURUSD" {
		t.Errorf("Sym=%q", v.S)
	}
	if v, _ := m.Get("Px"); !v.Null {
		t.Error("Px should be null")
	}
}

func TestUnknownTemplate(t *testing.T) {
	d := NewDecoder(map[uint32]*Template{})
	b := codec.AppendUint64(codec.AppendPMap(nil, []bool{true}), 99)
	if _, err := d.Decode(b, &Message{}); err == nil {
		t.Fatal("want error")
	}
}
