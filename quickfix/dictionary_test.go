package quickfix

import "testing"

func TestLoadBuiltinDictionaries(t *testing.T) {
	for _, n := range []string{"FIX40", "FIX41", "FIX42", "FIX43", "FIX44", "FIX50", "FIX50SP1"} {
		d, err := LoadBuiltin(n)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if len(d.Messages) == 0 || len(d.Fields) == 0 {
			t.Fatalf("%s: empty", n)
		}
	}
	d, _ := LoadBuiltin("FIX44")
	if d.BeginString != "FIX.4.4" {
		t.Fatal(d.BeginString)
	}
	nos := d.Messages["D"]
	if nos == nil || nos.Name != "NewOrderSingle" || !nos.Layout.Fields[11] || !nos.Layout.Fields[55] {
		t.Fatal("NewOrderSingle missing fields (component flattening)")
	}
	if g := nos.Layout.Groups[78]; g == nil || g.Delimiter != 79 {
		t.Fatalf("NoAllocs group wrong: %+v", g)
	}
	if !d.Messages["0"].Admin {
		t.Fatal("heartbeat should be admin")
	}
	if _, err := LoadBuiltin("nope"); err == nil {
		t.Fatal("expected error")
	}
}
