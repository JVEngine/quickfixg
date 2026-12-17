package fast

import (
	"os"
	"strings"
	"testing"

	"github.com/JVEngine/quickfixg/fast/codec"
)

func stringsReader(s string) *strings.Reader { return strings.NewReader(s) }

func TestMillenniumTemplates(t *testing.T) {
	f, err := os.Open("testdata/millennium_710.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tpls, err := ParseTemplates(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(tpls) < 10 {
		t.Fatalf("only %d templates", len(tpls))
	}
	logon := tpls[1]
	if logon == nil || logon.Name != "Logon" {
		t.Fatalf("template 1 = %+v", logon)
	}
	// templateRef headers are inlined: MessageType, SendingTime, then body.
	if logon.Fields[0].Name != "MessageType" || logon.Fields[1].Name != "SendingTime" {
		t.Errorf("header not inlined: %s, %s", logon.Fields[0].Name, logon.Fields[1].Name)
	}

	d := NewDecoder(tpls)
	// Logon: pmap(tid) | tid=1 | MessageType "A" | SendingTime | AppID null | HeartBtInt 30 | Username/Password/NewPassword/SessionStatus null
	b := codec.AppendPMap(nil, []bool{true})
	b = codec.AppendUint64(b, 1)
	b = codec.AppendASCII(b, "A")
	b = codec.AppendASCII(b, "20111201-10:00:00")
	b = codec.AppendNullableASCII(b, "", false)
	b = codec.AppendUint64(b, 30)
	for i := 0; i < 3; i++ {
		b = codec.AppendNullableASCII(b, "", false)
	}
	b = codec.AppendNullableUint64(b, 0, false)
	var m Message
	n, err := d.Decode(b, &m)
	if err != nil || n != len(b) {
		t.Fatalf("n=%d/%d err=%v", n, len(b), err)
	}
	if v, _ := m.Get("HeartBtInt"); v.U != 30 {
		t.Errorf("HeartBtInt=%d", v.U)
	}
	if v, _ := m.Get("Username"); !v.Null {
		t.Error("Username should be null")
	}
}

func TestOptionalSequenceLengthIsNullable(t *testing.T) {
	tpls, err := ParseTemplates(stringsReader(`<templates><template name="S" id="1">
	  <sequence name="Alts" presence="optional"><length name="N"/><string name="A"/></sequence>
	  <uint32 name="After"/></template></templates>`))
	if err != nil {
		t.Fatal(err)
	}
	b := codec.AppendUint64(codec.AppendPMap(nil, []bool{true}), 1)
	b = codec.AppendNullableUint64(b, 0, false) // absent sequence
	b = codec.AppendUint64(b, 9)
	var m Message
	if n, err := NewDecoder(tpls).Decode(b, &m); err != nil || n != len(b) {
		t.Fatalf("n=%d/%d err=%v", n, len(b), err)
	}
	if v, _ := m.Get("After"); v.U != 9 {
		t.Errorf("After=%d", v.U)
	}
}

func TestDecimalCopy(t *testing.T) {
	tpls, err := ParseTemplates(stringsReader(`<templates><template name="P" id="1">
	  <decimal name="Px" presence="optional"><copy/></decimal></template></templates>`))
	if err != nil {
		t.Fatal(err)
	}
	d := NewDecoder(tpls)
	b := codec.AppendPMap(nil, []bool{true, true})
	b = codec.AppendUint64(b, 1)
	b = codec.AppendNullableInt64(b, -2, true)
	b = codec.AppendInt64(b, 12550)
	var m Message
	if _, err := d.Decode(b, &m); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("Px"); v.Exp != -2 || v.Mant != 12550 {
		t.Errorf("Px=%+v", v)
	}
	b = codec.AppendPMap(nil, []bool{false, false})
	if _, err := d.Decode(b, &m); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("Px"); v.Exp != -2 || v.Mant != 12550 || v.Null {
		t.Errorf("copied Px=%+v", v)
	}
}

func TestDictionaryScopes(t *testing.T) {
	tpls, err := ParseTemplates(stringsReader(`<templates>
	 <template name="A" id="1"><uint32 name="X"><copy/></uint32></template>
	 <template name="B" id="2"><uint32 name="X"><copy/></uint32></template>
	 <template name="C" id="3" dictionary="template"><uint32 name="X"><copy/></uint32></template>
	 <template name="D" id="4"><uint32 name="X"><copy dictionary="d1" key="k"/></uint32></template>
	</templates>`))
	if err != nil {
		t.Fatal(err)
	}
	slot := func(id uint32) int { return tpls[id].Fields[0].Slot }
	if slot(1) != slot(2) {
		t.Error("global dictionary should be shared across templates")
	}
	if slot(3) == slot(1) || slot(4) == slot(1) || slot(3) == slot(4) {
		t.Error("template/user scopes must be separate")
	}

	d := NewDecoder(tpls)
	b := codec.AppendUint64(codec.AppendPMap(nil, []bool{true, true}), 1)
	var m Message
	if _, err := d.Decode(append(b, 0x85), &m); err != nil {
		t.Fatal(err)
	}
	// Template B copies the value last set by template A.
	if _, err := d.Decode(codec.AppendUint64(codec.AppendPMap(nil, []bool{true, false}), 2), &m); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("X"); v.U != 5 {
		t.Errorf("X=%d want 5", v.U)
	}
}

func TestDecimalExponentMantissaOperators(t *testing.T) {
	tpls, err := ParseTemplates(stringsReader(`<templates><template name="P" id="1">
	  <decimal name="Px"><exponent><copy value="-2"/></exponent><mantissa><delta/></mantissa></decimal>
	</template></templates>`))
	if err != nil {
		t.Fatal(err)
	}
	d := NewDecoder(tpls)
	var m Message
	// Exponent copied from the initial value, mantissa delta from 0.
	b := codec.AppendUint64(codec.AppendPMap(nil, []bool{true, false}), 1)
	if _, err := d.Decode(codec.AppendInt64(b, 100), &m); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("Px"); v.Exp != -2 || v.Mant != 100 {
		t.Fatalf("Px=%+v", v)
	}
	b = codec.AppendUint64(codec.AppendPMap(nil, []bool{true, false}), 1)
	if _, err := d.Decode(codec.AppendInt64(b, 5), &m); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Get("Px"); v.Exp != -2 || v.Mant != 105 {
		t.Fatalf("Px=%+v", v)
	}
}
