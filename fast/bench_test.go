package fast

import (
	"bufio"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

type capMsg struct {
	ch string
	b  []byte
}

func loadCapture(tb testing.TB) []capMsg {
	tb.Helper()
	f, err := os.Open("testdata/millennium_capture.hex")
	if err != nil {
		tb.Fatal(err)
	}
	defer f.Close()
	var out []capMsg
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		t := sc.Text()
		if t == "" || t[0] == '#' {
			continue
		}
		ch, h, _ := strings.Cut(t, " ")
		b, err := hex.DecodeString(h)
		if err != nil {
			tb.Fatal(err)
		}
		out = append(out, capMsg{ch, b})
	}
	return out
}

func BenchmarkDecode(b *testing.B) {
	tpls := loadMillennium(&testing.T{})
	msgs := loadCapture(b)
	decs := map[string]*Decoder{}
	for _, m := range msgs {
		if decs[m.ch] == nil {
			decs[m.ch] = NewDecoder(tpls)
		}
	}
	var total int
	for _, m := range msgs {
		total += len(m.b)
	}
	b.SetBytes(int64(total))
	b.ReportAllocs()
	var msg Message
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, d := range decs {
			d.Reset()
		}
		for _, m := range msgs {
			if _, err := decs[m.ch].Decode(m.b, &msg); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// After warm-up (dictionaries, intern table and value pools populated),
// decoding allocates only for values that are genuinely new every message
// (tail-coded SendingTime strings): well under one allocation per message.
func TestDecodeLowAlloc(t *testing.T) {
	tpls := loadMillennium(t)
	msgs := loadCapture(t)
	decs := map[string]*Decoder{}
	for _, m := range msgs {
		if decs[m.ch] == nil {
			decs[m.ch] = NewDecoder(tpls)
		}
	}
	var msg Message
	run := func() {
		for _, d := range decs {
			d.Reset()
		}
		for _, m := range msgs {
			if _, err := decs[m.ch].Decode(m.b, &msg); err != nil {
				t.Fatal(err)
			}
		}
	}
	run()
	if a := testing.AllocsPerRun(5, run); a > float64(len(msgs))/10 {
		t.Fatalf("allocs per pass = %v for %d messages", a, len(msgs))
	}
}
