package quickfix

import (
	"strings"
	"testing"
)

func mkMsg(body string) *Message {
	m := &Message{}
	for _, kv := range strings.Split(body, "|") {
		k, v, _ := strings.Cut(kv, "=")
		t := 0
		for _, c := range k {
			t = t*10 + int(c-'0')
		}
		m.Add(t, v)
	}
	return m
}

const hdr = "8=FIX.4.4|9=100|35=%s|49=A|56=B|34=2|52=20240101-10:00:00.000|"

func TestValidate(t *testing.T) {
	d, err := LoadBuiltin("FIX44")
	if err != nil {
		t.Fatal(err)
	}
	vs := DefaultValidation()
	h := func(mt string) string { return strings.Replace(hdr, "%s", mt, 1) }
	nos := "11=O1|21=1|55=IBM|54=1|60=20240101-10:00:00|38=100|40=1"
	cases := []struct {
		name   string
		msg    string
		reason int // -1 = valid
	}{
		{"valid", h("D") + nos + "|10=000", -1},
		{"bad msgtype", h("ZZ") + "10=000", RejectInvalidMsgType},
		{"missing required", h("D") + "11=O1|21=1|55=IBM|60=20240101-10:00:00|38=100|40=1|10=000", RejectRequiredTagMissing},
		{"bad enum", h("D") + "11=O1|21=1|55=IBM|54=Q|60=20240101-10:00:00|38=100|40=1|10=000", RejectValueOutOfRange},
		{"bad format", h("D") + "11=O1|21=1|55=IBM|54=1|60=20240101-10:00:00|38=abc|40=1|10=000", RejectIncorrectDataFormat},
		{"undefined tag", h("D") + nos + "|9999=1|10=000", RejectInvalidTagNumber},
		{"not for msg", h("D") + nos + "|98=0|10=000", RejectTagNotDefinedForMsg},
		{"empty", h("D") + "11=|21=1|55=IBM|54=1|60=20240101-10:00:00|38=100|40=1|10=000", RejectTagWithoutValue},
		{"dup", h("D") + nos + "|55=IBM|10=000", RejectTagAppearsMoreThanOnce},
		{"group ok", h("D") + nos + "|78=2|79=a1|80=5|79=a2|80=6|10=000", -1},
		{"group count", h("D") + nos + "|78=3|79=a1|80=5|79=a2|80=6|10=000", RejectIncorrectNumInGroup},
		{"group delim", h("D") + nos + "|78=1|80=5|79=a1|10=000", RejectIncorrectGroupDelimiter},
	}
	for _, c := range cases {
		e := d.Validate(mkMsg(c.msg), vs)
		got := -1
		if e != nil {
			got = e.Reason
		}
		if got != c.reason {
			t.Errorf("%s: got reason %d (%v), want %d", c.name, got, e, c.reason)
		}
	}
	// relaxed settings
	rs := vs
	rs.AllowUnknownMsgFields = true
	if e := d.Validate(mkMsg(h("D")+nos+"|9999=1|10=000"), rs); e != nil {
		t.Errorf("allow unknown: %v", e)
	}
}

func TestValidateFIX50BodyOnly(t *testing.T) {
	d, err := LoadBuiltin("FIX50SP1")
	if err != nil {
		t.Fatal(err)
	}
	m := mkMsg("8=FIXT.1.1|9=1|35=D|49=A|56=B|34=1|52=20240101-10:00:00|11=O|21=1|55=IBM|54=1|60=20240101-10:00:00|38=1|40=1|10=000")
	if e := d.Validate(m, DefaultValidation()); e != nil {
		t.Fatal(e)
	}
}
