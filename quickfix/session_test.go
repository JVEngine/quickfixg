package quickfix

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRoundTripAndChecksum(t *testing.T) {
	m := NewMessage("D")
	m.Set(TagBeginString, "FIX.4.4").Set(TagSenderCompID, "A").Set(TagTargetCompID, "B").SetInt(TagMsgSeqNum, 7)
	m.Set(TagSendingTime, "20240101-00:00:00.000").Set(11, "ORD1").Set(55, "AAPL")
	p, err := Parse(m.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if p.GetString(55) != "AAPL" || p.MsgType() != "D" {
		t.Fatalf("bad parse %s", p)
	}
	bad := append([]byte(nil), m.Bytes()...)
	bad[20] ^= 1
	if _, err := Parse(bad); err == nil {
		t.Fatal("expected error")
	}
}

func TestFrame(t *testing.T) {
	m := NewMessage("0")
	m.Set(TagBeginString, "FIX.4.4").Set(TagSenderCompID, "A").Set(TagTargetCompID, "B").SetInt(TagMsgSeqNum, 1)
	b := m.Bytes()
	if _, _, err := Frame(b[:len(b)-3]); err != ErrIncomplete {
		t.Fatalf("got %v", err)
	}
	two := append(append([]byte(nil), b...), b...)
	raw, rest, err := Frame(two)
	if err != nil || len(raw) != len(b) || len(rest) != len(b) {
		t.Fatal("frame failed", err)
	}
}

type testApp struct {
	mu     sync.Mutex
	logon  chan struct{}
	logout chan struct{}
	apps   chan *Message
}

func newApp() *testApp {
	return &testApp{logon: make(chan struct{}, 4), logout: make(chan struct{}, 4), apps: make(chan *Message, 16)}
}
func (a *testApp) OnCreate(SessionID)                    {}
func (a *testApp) OnLogon(SessionID)                     { a.logon <- struct{}{} }
func (a *testApp) OnLogout(SessionID)                    { a.logout <- struct{}{} }
func (a *testApp) ToAdmin(*Message, SessionID)           {}
func (a *testApp) FromAdmin(*Message, SessionID) error   { return nil }
func (a *testApp) ToApp(*Message, SessionID) error       { return nil }
func (a *testApp) FromApp(m *Message, _ SessionID) error { a.apps <- m; return nil }

func wait(t *testing.T, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
}

const cfgText = `
[DEFAULT]
BeginString=FIX.4.4
HeartBtInt=30
[SESSION]
ConnectionType=acceptor
SenderCompID=SRV
TargetCompID=CLI
SocketAcceptHost=127.0.0.1
SocketAcceptPort=0
`

func TestAcceptorInitiator(t *testing.T) {
	ss, err := ParseSettings(strings.NewReader(cfgText))
	if err != nil {
		t.Fatal(err)
	}
	sapp := newApp()
	acc, err := NewAcceptor(sapp, ss)
	if err != nil {
		t.Fatal(err)
	}
	acc.Start()
	defer acc.Stop()

	cs, err := ParseSettings(strings.NewReader(`
[DEFAULT]
BeginString=FIX.4.4
HeartBtInt=30
[SESSION]
ConnectionType=initiator
SenderCompID=CLI
TargetCompID=SRV
SocketConnectHost=127.0.0.1
SocketConnectPort=` + portOf(acc) + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	capp := newApp()
	ini, err := NewInitiator(capp, cs)
	if err != nil {
		t.Fatal(err)
	}
	ini.Start()
	defer ini.Stop()
	wait(t, capp.logon)
	wait(t, sapp.logon)

	cl := ini.Sessions()[0]
	for i := 0; i < 3; i++ {
		o := NewMessage("D").Set(11, "O").Set(21, "1").Set(55, "IBM").Set(54, "1").Set(60, UTCTimestamp(time.Now())).Set(38, "10").Set(40, "1")
		if err := cl.Send(o); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		select {
		case m := <-sapp.apps:
			if m.GetString(55) != "IBM" {
				t.Fatal("bad msg")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timeout app")
		}
	}
	if cl.Store().NextSenderSeqNum() != 5 { // logon + 3 orders
		t.Fatalf("seq %d", cl.Store().NextSenderSeqNum())
	}
	cl.Logout("bye")
	wait(t, capp.logout)
	wait(t, sapp.logout)
}

func portOf(a *Acceptor) string {
	s := a.Addr().String()
	return s[strings.LastIndex(s, ":")+1:]
}

// Resend: feed a session directly and check gap fill / replay.
func TestResendRequest(t *testing.T) {
	cfg := SessionConfig{ID: SessionID{"FIX.4.4", "S", "C"}, ConnectionType: "acceptor", HeartBtInt: 30}
	app := newApp()
	s := NewSession(cfg, app, nil)
	var sent [][]byte
	s.Connected(func(b []byte) error { sent = append(sent, append([]byte(nil), b...)); return nil }, func() {})
	mk := func(typ string, seq int) []byte {
		m := NewMessage(typ).Set(TagBeginString, "FIX.4.4").Set(TagSenderCompID, "C").Set(TagTargetCompID, "S").
			SetInt(TagMsgSeqNum, seq).Set(TagSendingTime, UTCTimestamp(time.Now()))
		return m.Bytes()
	}
	lg := NewMessage(MsgLogon)
	lg.Set(TagBeginString, "FIX.4.4").Set(TagSenderCompID, "C").Set(TagTargetCompID, "S").SetInt(TagMsgSeqNum, 1).
		Set(TagSendingTime, UTCTimestamp(time.Now())).SetInt(TagHeartBtInt, 30).SetInt(TagEncryptMethod, 0)
	s.HandleBytes(lg.Bytes())
	if !s.IsLoggedOn() {
		t.Fatal("not logged on")
	}
	_ = s.Send(NewMessage("D").Set(11, "1")) // seq 2
	rr := NewMessage(MsgResendRequest)
	rr.Set(TagBeginString, "FIX.4.4").Set(TagSenderCompID, "C").Set(TagTargetCompID, "S").SetInt(TagMsgSeqNum, 2).
		Set(TagSendingTime, UTCTimestamp(time.Now())).SetInt(TagBeginSeqNo, 1).SetInt(TagEndSeqNo, 0)
	n := len(sent)
	s.HandleBytes(rr.Bytes())
	got := sent[n:]
	if len(got) != 2 {
		t.Fatalf("expected gapfill + replay, got %d", len(got))
	}
	g, _ := Parse(got[0])
	if g.MsgType() != MsgSequenceReset || g.GetString(TagGapFillFlag) != "Y" || g.GetString(TagNewSeqNo) != "2" {
		t.Fatalf("bad gapfill %s", g)
	}
	r, _ := Parse(got[1])
	if r.GetString(11) != "1" || r.GetString(TagPossDupFlag) != "Y" {
		t.Fatalf("bad replay %s", r)
	}
	// gap: seq 5 arrives when 3 expected -> resend request for 3
	n = len(sent)
	s.HandleBytes(mk("D", 5))
	q, _ := Parse(sent[n])
	if q.MsgType() != MsgResendRequest || q.GetString(TagBeginSeqNo) != "3" {
		t.Fatalf("expected resend request, got %s", q)
	}
}

func TestFileStore(t *testing.T) {
	p := t.TempDir() + "/s.store"
	s, err := NewFileStore(p)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Save(1, []byte("8=FIX\x019=1\x01"))
	_ = s.SetNextSenderSeqNum(2)
	_ = s.SetNextTargetSeqNum(5)
	s.Close()
	s2, _ := NewFileStore(p)
	defer s2.Close()
	if s2.NextSenderSeqNum() != 2 || s2.NextTargetSeqNum() != 5 || len(s2.Get(1, 0)) != 1 {
		t.Fatal("replay failed")
	}
}

func TestInvalidMessageRejected(t *testing.T) {
	d, _ := LoadBuiltin("FIX44")
	cfg := SessionConfig{ID: SessionID{"FIX.4.4", "S", "C"}, ConnectionType: "acceptor", HeartBtInt: 30,
		Dictionary: d, Validation: DefaultValidation()}
	app := newApp()
	s := NewSession(cfg, app, nil)
	var sent [][]byte
	s.Connected(func(b []byte) error { sent = append(sent, append([]byte(nil), b...)); return nil }, func() {})
	base := func(m *Message, seq int) []byte {
		m.Set(TagBeginString, "FIX.4.4").Set(TagSenderCompID, "C").Set(TagTargetCompID, "S").
			SetInt(TagMsgSeqNum, seq).Set(TagSendingTime, UTCTimestamp(time.Now()))
		return m.Bytes()
	}
	s.HandleBytes(base(NewMessage(MsgLogon).SetInt(TagHeartBtInt, 30).SetInt(TagEncryptMethod, 0), 1))
	n := len(sent)
	s.HandleBytes(base(NewMessage("D").Set(11, "O").Set(55, "IBM"), 2)) // missing required fields
	if len(sent) != n+1 {
		t.Fatalf("expected one reject, got %d", len(sent)-n)
	}
	r, _ := Parse(sent[n])
	if r.MsgType() != MsgReject || r.GetString(373) != "1" || r.GetString(TagRefSeqNum) != "2" {
		t.Fatalf("bad reject %s", r)
	}
	select {
	case <-app.apps:
		t.Fatal("invalid message must not reach application")
	default:
	}
	if s.Store().NextTargetSeqNum() != 3 {
		t.Fatal("target seq must advance past rejected message")
	}
}
