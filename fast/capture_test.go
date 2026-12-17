package fast

import (
	"bufio"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

// Decodes real Millennium binary payloads, one decoder per channel, in capture
// order so copy/increment/tail state carries across messages.
func TestMillenniumCapture(t *testing.T) {
	f, err := os.Open("testdata/millennium_710.xml")
	if err != nil {
		t.Fatal(err)
	}
	tpls, err := ParseTemplates(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	cap, err := os.Open("testdata/millennium_capture.hex")
	if err != nil {
		t.Fatal(err)
	}
	defer cap.Close()

	decs := map[string]*Decoder{}
	seen := map[string]int{}
	sc := bufio.NewScanner(cap)
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		if strings.HasPrefix(text, "#") || text == "" {
			continue
		}
		ch, h, _ := strings.Cut(text, " ")
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatalf("line %d: %v", line, err)
		}
		if decs[ch] == nil {
			decs[ch] = NewDecoder(tpls)
		}
		var m Message
		n, err := decs[ch].Decode(b, &m)
		if err != nil || n != len(b) {
			t.Fatalf("line %d (%s): n=%d/%d err=%v", line, m.Template, n, len(b), err)
		}
		seen[m.Template]++
	}
	for _, name := range []string{"Heartbeat", "SecurityStatus", "MDIncrementalRefresh", "SecurityDefinition"} {
		if seen[name] == 0 {
			t.Errorf("no %s messages decoded: %v", name, seen)
		}
	}
}

// Channel 4 was captured mid-session: no message names its template and the
// earlier messages that set copy state are missing. The template must be
// inferred from the data, and decoding must be lenient about missing state.
func TestMidstreamInference(t *testing.T) {
	f, err := os.Open("testdata/millennium_710.xml")
	if err != nil {
		t.Fatal(err)
	}
	tpls, err := ParseTemplates(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	cap, err := os.Open("testdata/millennium_channel4_midstream.hex")
	if err != nil {
		t.Fatal(err)
	}
	defer cap.Close()
	var msgs [][]byte
	sc := bufio.NewScanner(cap)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		_, h, _ := strings.Cut(sc.Text(), " ")
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, b)
	}
	d := NewDecoder(tpls)
	id, err := d.InferTemplate(msgs[:20])
	if err != nil || tpls[id].Name != "MarketDataSnapshot" {
		t.Fatalf("inferred %d %v", id, err)
	}
	d.Lenient = true
	for i, b := range msgs {
		var m Message
		if n, err := d.Decode(b, &m); err != nil || n != len(b) || m.Template != "MarketDataSnapshot" {
			t.Fatalf("msg %d: n=%d/%d %s err=%v", i, n, len(b), m.Template, err)
		}
		if i == 0 {
			if s, _ := m.Get("Symbol"); s.S != "GIB" {
				t.Fatalf("Symbol = %q", s.S)
			}
		}
	}
	var m Message
	if _, err := NewDecoder(tpls).Decode(msgs[0], &m); err == nil {
		t.Fatal("strict decoder should reject a message that relies on missing state")
	}
}
