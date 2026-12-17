package fast

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/JVEngine/quickfixg/fast/ops"
)

func loadMillennium(t *testing.T) map[uint32]*Template {
	t.Helper()
	f, err := os.Open("testdata/millennium_710.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tpls, err := ParseTemplates(f)
	if err != nil {
		t.Fatal(err)
	}
	return tpls
}

func cloneMsg(m *Message) Message {
	c := *m
	c.Fields = append([]Value(nil), m.Fields...)
	return c
}

// Re-encodes every real captured message and checks the decoded result is identical.
func TestEncoderRoundTripCapture(t *testing.T) {
	tpls := loadMillennium(t)
	cap, err := os.Open("testdata/millennium_capture.hex")
	if err != nil {
		t.Fatal(err)
	}
	defer cap.Close()
	type pair struct {
		dec *Decoder
		enc *Encoder
		out *Decoder
	}
	chans := map[string]*pair{}
	sc := bufio.NewScanner(cap)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		if strings.HasPrefix(text, "#") || text == "" {
			continue
		}
		ch, h, _ := strings.Cut(text, " ")
		b, _ := hex.DecodeString(h)
		p := chans[ch]
		if p == nil {
			p = &pair{NewDecoder(tpls), NewEncoder(tpls), NewDecoder(tpls)}
			chans[ch] = p
		}
		var m, m2 Message
		if _, err := p.dec.Decode(b, &m); err != nil {
			t.Fatalf("line %d: %v", line, err)
		}
		enc, err := p.enc.Encode(nil, &m)
		if err != nil {
			t.Fatalf("line %d (%s): encode: %v", line, m.Template, err)
		}
		if n, err := p.out.Decode(enc, &m2); err != nil || n != len(enc) {
			t.Fatalf("line %d (%s): redecode n=%d/%d: %v", line, m.Template, n, len(enc), err)
		}
		if !reflect.DeepEqual(m.Fields, m2.Fields) {
			t.Fatalf("line %d (%s): round trip mismatch\n got %+v\nwant %+v", line, m.Template, m2.Fields, m.Fields)
		}
	}
}

// synth builds a deterministic value for every field; optional fields are
// null on every other message. Strings keep a fixed length so tail stays encodable.
func synth(ins []Instr, seed int) []Value {
	var out []Value
	for i := range ins {
		in := &ins[i]
		v := Value{Name: in.Name, Kind: in.Kind}
		if in.Optional && (seed+i)%3 == 1 {
			v.Null = true
			if in.Kind == Group || in.Kind == Sequence {
				continue
			}
			out = append(out, v)
			continue
		}
		n := seed*7 + i + 1
		switch in.Kind {
		case Int32, Int64:
			v.I = int64(n)
			if in.Op == ops.Constant {
				v.I, _ = strconv.ParseInt(in.Initial, 10, 64)
			}
		case Uint32, Uint64:
			v.U = uint64(n)
			if in.Op == ops.Constant {
				v.U, _ = strconv.ParseUint(in.Initial, 10, 64)
			}
		case Decimal:
			v.Exp, v.Mant = int64(-(n % 5)), int64(n*1000+seed)
			if in.Op == ops.Constant {
				d, _ := ops.ParseDecimal(in.Initial)
				v.Exp, v.Mant = int64(d.Exp), d.Mant
			}
		case ASCII, Unicode, ByteVector:
			v.S = string([]byte{'A' + byte(n%26), 'a' + byte(seed%26), 'x'})
			if in.Op == ops.Constant {
				v.S = in.Initial
			}
			if in.Kind != ASCII {
				v.B = []byte(v.S)
			}
		case Group:
			v.Grp = synth(in.Children, seed+1)
		case Sequence:
			for k := 0; k < seed%3; k++ {
				v.Seq = append(v.Seq, synth(in.Children, seed+k))
			}
		}
		out = append(out, v)
	}
	return out
}

func normalize(vs []Value) {
	for i := range vs {
		if vs[i].Kind == Unicode || vs[i].Kind == ByteVector {
			if vs[i].B == nil && !vs[i].Null {
				vs[i].B = []byte{}
			}
		}
		if len(vs[i].Seq) == 0 {
			vs[i].Seq = nil
		}
		if len(vs[i].Grp) == 0 {
			vs[i].Grp = nil
		}
		normalize(vs[i].Grp)
		for _, e := range vs[i].Seq {
			normalize(e)
		}
	}
}

// Every template, including ones absent from the captures, must survive an
// encode/decode round trip across several messages that share dictionary state.
func TestEncoderRoundTripAllTemplates(t *testing.T) {
	tpls := loadMillennium(t)
	ids := make([]int, 0, len(tpls))
	for id := range tpls {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	for _, id := range ids {
		tpl := tpls[uint32(id)]
		t.Run(tpl.Name, func(t *testing.T) {
			enc, dec := NewEncoder(tpls), NewDecoder(tpls)
			for seed := 0; seed < 6; seed++ {
				msg := Message{TemplateID: tpl.ID, Fields: synth(tpl.Fields, seed)}
				b, err := enc.Encode(nil, &msg)
				if err != nil {
					t.Fatalf("seed %d: encode: %v", seed, err)
				}
				var got Message
				if n, err := dec.Decode(b, &got); err != nil || n != len(b) {
					t.Fatalf("seed %d: decode n=%d/%d: %v", seed, n, len(b), err)
				}
				want := cloneMsg(&msg)
				normalize(want.Fields)
				normalize(got.Fields)
				if got.TemplateID != tpl.ID || !reflect.DeepEqual(got.Fields, want.Fields) {
					t.Fatalf("seed %d: mismatch: %s", seed, firstDiff(got.Fields, want.Fields))
				}
			}
		})
	}
}

func firstDiff(got, want []Value) string {
	if len(got) != len(want) {
		return "field count " + strconv.Itoa(len(got)) + " != " + strconv.Itoa(len(want))
	}
	for i := range got {
		g, w := got[i], want[i]
		if !reflect.DeepEqual(g.Grp, w.Grp) || !reflect.DeepEqual(g.Seq, w.Seq) {
			if len(g.Grp)+len(w.Grp) > 0 && !reflect.DeepEqual(g.Grp, w.Grp) {
				return g.Name + "/" + firstDiff(g.Grp, w.Grp)
			}
			for k := range w.Seq {
				if k >= len(g.Seq) {
					return g.Name + " seq length"
				}
				if !reflect.DeepEqual(g.Seq[k], w.Seq[k]) {
					return g.Name + "/" + firstDiff(g.Seq[k], w.Seq[k])
				}
			}
			return g.Name + " seq length"
		}
		g.Seq, w.Seq, g.Grp, w.Grp = nil, nil, nil, nil
		if !reflect.DeepEqual(g, w) {
			return fmt.Sprintf("%s: got %+v want %+v", g.Name, g, w)
		}
	}
	return "unknown"
}
