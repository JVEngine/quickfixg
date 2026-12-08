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
