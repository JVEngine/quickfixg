package fast_test

import (
	"fmt"
	"strings"

	"github.com/JVEngine/quickfixg/fast"
)

const exampleTemplates = `<templates xmlns="http://www.fixprotocol.org/ns/fast/td/1.1">
  <template name="Tick" id="1">
    <string name="Symbol"><copy/></string>
    <uInt32 name="Qty" presence="optional"/>
    <decimal name="Px"/>
  </template>
</templates>`

func Example() {
	tpls, err := fast.ParseTemplates(strings.NewReader(exampleTemplates))
	if err != nil {
		panic(err)
	}
	enc := fast.NewEncoder(tpls)
	dec := fast.NewDecoder(tpls)

	in := &fast.Message{TemplateID: 1, Fields: []fast.Value{
		{Name: "Symbol", Kind: fast.ASCII, S: "BXPHARMA"},
		{Name: "Qty", Kind: fast.Uint32, U: 100},
		{Name: "Px", Kind: fast.Decimal, Mant: 32795, Exp: -1},
	}}
	wire, err := enc.Encode(nil, in)
	if err != nil {
		panic(err)
	}

	var out fast.Message
	if _, err := dec.Decode(wire, &out); err != nil {
		panic(err)
	}
	px, _ := dec.Accessor(1, "Px")
	sym, _ := dec.Accessor(1, "Symbol")
	fmt.Println(out.Template, sym.String(&out), px.Float(&out))
	// Output: Tick BXPHARMA 3279.5
}

func ExampleChannel() {
	tpls, _ := fast.ParseTemplates(strings.NewReader(`<templates xmlns="http://www.fixprotocol.org/ns/fast/td/1.1">
  <template name="Seq" id="2"><uInt64 name="ApplSeqNum"/></template></templates>`))
	enc := fast.NewEncoder(tpls)
	ch := fast.NewChannel(tpls)
	ch.OnGap = func(g fast.Gap) { fmt.Println("missed", g.Missing()) }

	var msg fast.Message
	for _, seq := range []uint64{1, 2, 5} {
		wire, _ := enc.Encode(nil, &fast.Message{TemplateID: 2, Fields: []fast.Value{
			{Name: "ApplSeqNum", Kind: fast.Uint64, U: seq}}})
		if err := ch.Handle(wire, &msg); err != nil {
			panic(err)
		}
	}
	// Output: missed 2
}
