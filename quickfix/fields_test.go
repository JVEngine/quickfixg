package quickfix

import (
	"testing"
	"time"
)

func TestTypedFields(t *testing.T) {
	m := NewMessage("D")
	m.SetBool(114, true).SetFloat(44, 1e-7).SetFloatPrec(31, 12.5, 4)
	if b, _ := m.GetBool(114); !b {
		t.Fatal("bool")
	}
	if m.GetString(44) != "0.0000001" || m.GetString(31) != "12.5000" {
		t.Fatalf("float %q %q", m.GetString(44), m.GetString(31))
	}
	now := time.Date(2024, 1, 2, 3, 4, 5, 6000000, time.UTC)
	m.SetTime(60, now)
	got, err := m.GetTime(60)
	if err != nil || !got.Equal(now) {
		t.Fatal(got, err)
	}
	if _, err := m.GetBool(999); err == nil {
		t.Fatal("expected error")
	}
}

func TestGroupHelpers(t *testing.T) {
	m := NewMessage("D")
	m.AddGroup(78, []Field{{79, "a"}, {80, "1"}}, []Field{{79, "b"}, {80, "2"}})
	m.Set(55, "X")
	g := m.Group(78, 79)
	if len(g) != 2 || g[1][0].Value != "b" || len(g[0]) != 2 {
		t.Fatalf("%v", g)
	}
	if m.GetString(78) != "2" {
		t.Fatal("count")
	}
}
