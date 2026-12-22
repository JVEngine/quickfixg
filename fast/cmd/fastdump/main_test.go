package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunDecodesCapture(t *testing.T) {
	in := "# comment\n5 c083b032303235313032392d30353a32313a31322e3930333136b7b128be\n"
	var out bytes.Buffer
	if err := run("../../testdata/millennium_710.xml", false, "", strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Heartbeat(3)") || !strings.Contains(out.String(), "AppNewSeqNum=") {
		t.Fatalf("unexpected output: %s", out.String())
	}
}

func TestRunReportsFailures(t *testing.T) {
	var out bytes.Buffer
	err := run("../../testdata/millennium_710.xml", false, "", strings.NewReader("c0\n"), &out)
	if err == nil || !strings.Contains(out.String(), "ERROR") {
		t.Fatalf("err=%v out=%s", err, out.String())
	}
}
