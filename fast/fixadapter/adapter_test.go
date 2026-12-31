package fixadapter

import (
	"bufio"
	"encoding/hex"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/JVEngine/quickfixg/fast"
)

func templates(t *testing.T) map[uint32]*fast.Template {
	t.Helper()
	f, err := os.Open("../testdata/millennium_710.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tpls, err := fast.ParseTemplates(f)
	if err != nil {
		t.Fatal(err)
	}
	return tpls
}

func TestFormatDecimal(t *testing.T) {
	for _, c := range []struct {
		m, e int64
		want string
	}{{32795, -1, "3279.5"}, {5, -3, "0.005"}, {-12, -1, "-1.2"}, {7, 2, "700"}, {0, -2, "0"}, {100, 0, "100"}} {
		if got := formatDecimal(c.m, c.e); got != c.want {
			t.Errorf("formatDecimal(%d,%d) = %q, want %q", c.m, c.e, got, c.want)
		}
		if c.m == 0 {
			continue
		}
		m, e, err := parseDecimal(c.want)
		if err != nil || formatDecimal(m, e) != c.want {
			t.Errorf("parseDecimal(%q) = %d,%d,%v", c.want, m, e, err)
		}
	}
}

// Real MDIncrementalRefresh from the Millennium capture: FAST -> FIX -> FAST
// must preserve the fields and the repeating group.
func TestCaptureRoundTrip(t *testing.T) {
	tpls := templates(t)
	decs := map[string]*fast.Decoder{}
	checked := 0
	for _, c := range loadCapture(t) {
		d := decs[c.ch]
		if d == nil {
			d = fast.NewDecoder(tpls)
			decs[c.ch] = d
		}
		var msg fast.Message
		if _, err := d.Decode(c.b, &msg); err != nil || msg.TemplateID != 20 {
			continue
		}
		fm, err := ToFIX(tpls, &msg)
		if err != nil {
			t.Fatal(err)
		}
		if fm.GetString(35) != "X" {
			t.Fatalf("35 = %q", fm.GetString(35))
		}
		n, err := fm.GetInt(268)
		if err != nil || n == 0 {
			t.Fatalf("268: %d %v", n, err)
		}
		back, err := FromFIX(tpls, 20, fm)
		if err != nil {
			t.Fatal(err)
		}
		fm2, err := ToFIX(tpls, back)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fm.Fields(), fm2.Fields()) {
			t.Fatalf("FIX differs after round trip:\n%v\n%v", fm.Fields(), fm2.Fields())
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no MDIncrementalRefresh in capture")
	}
}

type capMsg struct {
	ch string
	b  []byte
}

func loadCapture(t *testing.T) []capMsg {
	t.Helper()
	f, err := os.Open("../testdata/millennium_capture.hex")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []capMsg
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := sc.Text()
		if l == "" || l[0] == '#' {
			continue
		}
		ch, h, _ := strings.Cut(l, " ")
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, capMsg{ch, b})
	}
	return out
}
