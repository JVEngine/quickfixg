package quickfix

import (
	"strings"
	"testing"
)

func TestFIXTDictionarySettings(t *testing.T) {
	settings, err := ParseSettings(strings.NewReader(`
[DEFAULT]
BeginString=FIXT.1.1
TransportDataDictionary=FIX50SP1
AppDataDictionary=FIX44
[SESSION]
ConnectionType=initiator
SenderCompID=A
TargetCompID=B
SocketConnectHost=127.0.0.1
SocketConnectPort=1
`))
	if err != nil {
		t.Fatal(err)
	}
	configs, err := settings.Configs()
	if err != nil {
		t.Fatal(err)
	}
	cfg := configs[0]
	if cfg.TransportDictionary == nil || cfg.TransportDictionary.BeginString != "FIXT.1.1" {
		t.Fatalf("transport dictionary = %#v", cfg.TransportDictionary)
	}
	if cfg.Dictionary == nil || cfg.Dictionary.Messages["D"] == nil {
		t.Fatalf("application dictionary missing NewOrderSingle: %#v", cfg.Dictionary)
	}
}

func TestFIXTDictionarySettingsRequireTransport(t *testing.T) {
	settings, err := ParseSettings(strings.NewReader(`
[DEFAULT]
BeginString=FIXT.1.1
AppDataDictionary=FIX44
[SESSION]
ConnectionType=initiator
SenderCompID=A
TargetCompID=B
SocketConnectHost=127.0.0.1
SocketConnectPort=1
`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Configs(); err == nil || !strings.Contains(err.Error(), "TransportDataDictionary required") {
		t.Fatalf("Configs() error = %v", err)
	}
}

func TestFIXTTransportDictionaryMustUseFIXTVersion(t *testing.T) {
	settings, err := ParseSettings(strings.NewReader(`
[DEFAULT]
BeginString=FIXT.1.1
TransportDataDictionary=FIX44
AppDataDictionary=FIX44
[SESSION]
ConnectionType=initiator
SenderCompID=A
TargetCompID=B
SocketConnectHost=127.0.0.1
SocketConnectPort=1
`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Configs(); err == nil || !strings.Contains(err.Error(), "must be a FIXT.1.1 dictionary") {
		t.Fatalf("Configs() error = %v", err)
	}
}

func TestFIXTValidationRoutesByMessageClass(t *testing.T) {
	headerFields := func(tags ...int) map[int]bool {
		fields := make(map[int]bool, len(tags))
		for _, tag := range tags {
			fields[tag] = false
		}
		return fields
	}
	transport := &DataDictionary{
		Fields: map[int]*FieldDef{
			1128: {Tag: 1128, Name: "ApplVerID", Type: "STRING"},
		},
		Header:  &Layout{Fields: headerFields(8, 9, 35, 49, 56, 34, 52, 1128), Groups: map[int]*GroupDef{}},
		Trailer: newLayout(),
		Messages: map[string]*MessageDef{
			MsgHeartbeat: {Type: MsgHeartbeat, Layout: newLayout(), Admin: true},
		},
	}
	appDictionary := &DataDictionary{
		Fields: map[int]*FieldDef{
			55: {Tag: 55, Name: "Symbol", Type: "STRING"},
		},
		Header:  &Layout{Fields: headerFields(8, 9, 35, 49, 56, 34, 52), Groups: map[int]*GroupDef{}},
		Trailer: newLayout(),
		Messages: map[string]*MessageDef{
			"D": {Type: "D", Layout: &Layout{Fields: map[int]bool{55: false}, Groups: map[int]*GroupDef{}}},
		},
	}
	s := NewSession(SessionConfig{
		ID:                  SessionID{BeginString: "FIXT.1.1"},
		TransportDictionary: transport,
		Dictionary:          appDictionary,
		Validation:          DefaultValidation(),
	}, newApp(), nil)
	for _, test := range []struct {
		msgType string
		body    string
	}{
		{msgType: MsgHeartbeat},
		{msgType: "D", body: "|1128=9|55=IBM"},
	} {
		m := mkMsg("8=FIXT.1.1|9=0|35=" + test.msgType + "|49=A|56=B|34=1|52=20240101-10:00:00" + test.body)
		if err := s.validate(m); err != nil {
			t.Errorf("MsgType %s: %v", test.msgType, err)
		}
	}
}
