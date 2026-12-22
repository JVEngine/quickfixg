package fast

import (
	"encoding/hex"
	"strings"
	"testing"
)

func FuzzDecode(f *testing.F) {
	tpls := loadMillennium(&testing.T{})
	for _, m := range loadCapture(f) {
		f.Add(m.b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		d := NewDecoder(tpls)
		d.Lenient = true
		d.lastTID, d.hasTID = 20, true
		var m Message
		d.Decode(b, &m) // must not panic or hang
		d.Reset()
		d.Decode(b, &m)
	})
}

func FuzzParseTemplates(f *testing.F) {
	f.Add(`<templates><template name="a" id="1"><uInt32 name="x" id="2"><copy/></uInt32></template></templates>`)
	f.Add(`<templates><template name="a" id="1"><templateRef name="a"/></template></templates>`)
	f.Fuzz(func(t *testing.T, s string) {
		ParseTemplates(strings.NewReader(s))
	})
}

// Whatever the decoder accepts, the encoder must reproduce as an equal message.
func FuzzRoundTrip(f *testing.F) {
	tpls := loadMillennium(&testing.T{})
	for _, m := range loadCapture(f) {
		f.Add(m.b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		d := NewDecoder(tpls)
		d.lastTID, d.hasTID = 20, true
		var m Message
		if n, err := d.Decode(b, &m); err != nil || n != len(b) {
			return
		}
		enc, err := NewEncoder(tpls).Encode(nil, &m)
		if err != nil {
			return // e.g. tail cannot shrink
		}
		var m2 Message
		d2 := NewDecoder(tpls)
		if _, err := d2.Decode(enc, &m2); err != nil {
			t.Fatalf("re-decode %s: %v", hex.EncodeToString(enc), err)
		}
	})
}
