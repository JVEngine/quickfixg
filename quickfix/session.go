package quickfix

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// Application receives session events (QuickFIX/J Application interface).
// Callbacks are invoked without session locks held, so they may call Send.
type Application interface {
	OnCreate(id SessionID)
	OnLogon(id SessionID)
	OnLogout(id SessionID)
	ToAdmin(msg *Message, id SessionID)
	FromAdmin(msg *Message, id SessionID) error
	ToApp(msg *Message, id SessionID) error
	FromApp(msg *Message, id SessionID) error
}

// ErrDoNotSend may be returned from ToApp to suppress a message.
var ErrDoNotSend = errors.New("do not send")

// ErrNotConnected is returned by Send when the session has no connection.
var ErrNotConnected = errors.New("session not connected")

// Session implements the FIX session layer protocol.
type Session struct {
	cfg         SessionConfig
	app         Application
	store       MessageStore
	isInitiator bool
	now         func() time.Time

	mu          sync.Mutex
	out         func([]byte) error
	closeConn   func()
	loggedOn    bool
	logoutSent  bool
	lastSent    time.Time
	lastRecv    time.Time
	testReqID   string
	testReqSent time.Time
	queue       map[int]*Message
	deferred    []func()
	inSchedule  bool
}

// NewSession creates a session. store may be nil for an in-memory store.
func NewSession(cfg SessionConfig, app Application, store MessageStore) *Session {
	if store == nil {
		store = NewMemoryStore()
	}
	if cfg.ID.BeginString == "FIXT.1.1" && cfg.Dictionary != nil && cfg.TransportDictionary != nil {
		cfg.Dictionary = withTransportDictionary(cfg.Dictionary, cfg.TransportDictionary)
	}
	s := &Session{cfg: cfg, app: app, store: store, isInitiator: cfg.ConnectionType == "initiator",
		now: time.Now, queue: map[int]*Message{}}
	s.inSchedule = cfg.Schedule.IsSessionTime(time.Now())
	app.OnCreate(cfg.ID)
	return s
}

// ID returns the session identifier.
func (s *Session) ID() SessionID { return s.cfg.ID }

// IsLoggedOn reports logon state.
func (s *Session) IsLoggedOn() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.loggedOn }

// Store exposes the message store.
func (s *Session) Store() MessageStore { return s.store }

func (s *Session) run() {
	s.mu.Lock()
	d := s.deferred
	s.deferred = nil
	s.mu.Unlock()
	for _, f := range d {
		f()
	}
}

func (s *Session) later(f func()) { s.deferred = append(s.deferred, f) }

// Connected attaches a transport. For initiators this sends Logon.
func (s *Session) Connected(write func([]byte) error, closeFn func()) {
	s.mu.Lock()
	if !s.cfg.Schedule.IsSessionTime(s.now()) {
		s.mu.Unlock()
		closeFn() // outside the configured session window
		return
	}
	s.out, s.closeConn = write, closeFn
	s.loggedOn, s.logoutSent, s.testReqID = false, false, ""
	s.lastSent, s.lastRecv = s.now(), s.now()
	if s.isInitiator {
		s.sendLogon()
	}
	s.mu.Unlock()
	s.run()
}

// Disconnected detaches the transport.
func (s *Session) Disconnected() {
	s.mu.Lock()
	s.disconnectLocked()
	s.mu.Unlock()
	s.run()
}

func (s *Session) disconnectLocked() {
	if s.out == nil {
		return
	}
	was := s.loggedOn
	s.out, s.loggedOn = nil, false
	if c := s.closeConn; c != nil {
		s.closeConn = nil
		c()
	}
	s.queue = map[int]*Message{}
	if was {
		s.later(func() { s.app.OnLogout(s.cfg.ID) })
	}
}

// Send stamps and sends an application message.
func (s *Session) Send(msg *Message) error {
	s.mu.Lock()
	if s.out == nil || !s.loggedOn {
		s.mu.Unlock()
		return ErrNotConnected
	}
	err := s.sendLocked(msg.Clone(), false)
	s.mu.Unlock()
	s.run()
	return err
}

// Logout initiates a logout.
func (s *Session) Logout(text string) {
	s.mu.Lock()
	s.sendLogoutLocked(text)
	s.mu.Unlock()
	s.run()
}

func (s *Session) header(m *Message) {
	m.Set(TagBeginString, s.cfg.ID.BeginString)
	m.Set(TagSenderCompID, s.cfg.ID.SenderCompID)
	m.Set(TagTargetCompID, s.cfg.ID.TargetCompID)
	m.Set(TagSendingTime, UTCTimestamp(s.now()))
}

func isAdmin(t string) bool {
	switch t {
	case MsgHeartbeat, MsgTestRequest, MsgResendRequest, MsgReject, MsgSequenceReset, MsgLogout, MsgLogon:
		return true
	}
	return false
}

// sendLocked assigns a sequence number, persists and writes.
func (s *Session) sendLocked(m *Message, admin bool) error {
	if s.out == nil {
		return ErrNotConnected
	}
	s.header(m)
	t := m.MsgType()
	if isAdmin(t) {
		s.app.ToAdmin(m, s.cfg.ID)
	} else if err := s.app.ToApp(m, s.cfg.ID); err != nil {
		if errors.Is(err, ErrDoNotSend) {
			return nil
		}
		return err
	}
	seq := s.store.NextSenderSeqNum()
	m.SetInt(TagMsgSeqNum, seq)
	raw := m.Bytes()
	if err := s.store.Save(seq, raw); err != nil {
		return err
	}
	if err := s.store.SetNextSenderSeqNum(seq + 1); err != nil {
		return err
	}
	s.lastSent = s.now()
	return s.out(raw)
}

func (s *Session) sendLogon() {
	m := NewMessage(MsgLogon)
	m.SetInt(TagEncryptMethod, 0)
	m.SetInt(TagHeartBtInt, s.cfg.HeartBtInt)
	if s.cfg.ResetOnLogon {
		_ = s.store.Reset()
		m.Set(TagResetSeqNum, "Y")
	}
	_ = s.sendLocked(m, true)
}

func (s *Session) sendLogoutLocked(text string) {
	if s.logoutSent || s.out == nil {
		return
	}
	s.logoutSent = true
	m := NewMessage(MsgLogout)
	if text != "" {
		m.Set(TagText, text)
	}
	_ = s.sendLocked(m, true)
}

// HandleBytes processes one raw FIX message from the transport.
func (s *Session) HandleBytes(raw []byte) {
	m, err := Parse(raw)
	if err != nil {
		return // garbled messages are ignored per FIX spec
	}
	s.mu.Lock()
	s.next(m)
	s.mu.Unlock()
	s.run()
}

func (s *Session) next(m *Message) {
	if s.out == nil {
		return
	}
	id := s.cfg.ID
	if m.GetString(TagBeginString) != id.BeginString {
		s.sendLogoutLocked("Incorrect BeginString")
		s.disconnectLocked()
		return
	}
	if m.GetString(TagSenderCompID) != id.TargetCompID || m.GetString(TagTargetCompID) != id.SenderCompID {
		s.sendReject(m, "CompID problem")
		s.sendLogoutLocked("CompID problem")
		s.disconnectLocked()
		return
	}
	t := m.MsgType()
	if !s.loggedOn && t != MsgLogon {
		s.disconnectLocked()
		return
	}
	s.lastRecv = s.now()
	s.testReqID = ""
	if t == MsgLogon && m.GetString(TagResetSeqNum) == "Y" {
		if s.isInitiator {
			_ = s.store.SetNextTargetSeqNum(1)
		} else {
			_ = s.store.Reset()
		}
	}
	seq, err := m.GetInt(TagMsgSeqNum)
	if err != nil {
		s.sendLogoutLocked("Missing MsgSeqNum")
		s.disconnectLocked()
		return
	}
	if t == MsgSequenceReset && m.GetString(TagGapFillFlag) != "Y" {
		s.handleSeqReset(m) // reset mode ignores MsgSeqNum
		return
	}
	exp := s.store.NextTargetSeqNum()
	switch {
	case seq > exp:
		s.queue[seq] = m
		if t == MsgResendRequest {
			// process immediately; resend requests do not depend on ordering
			delete(s.queue, seq)
			s.dispatch(m)
		}
		rr := NewMessage(MsgResendRequest)
		rr.SetInt(TagBeginSeqNo, exp)
		rr.SetInt(TagEndSeqNo, 0)
		_ = s.sendLocked(rr, true)
	case seq < exp:
		if m.GetString(TagPossDupFlag) == "Y" {
			return
		}
		s.sendLogoutLocked(fmt.Sprintf("MsgSeqNum too low, expecting %d but received %d", exp, seq))
		s.disconnectLocked()
	default:
		if t == MsgSequenceReset { // gap fill
			s.handleSeqReset(m)
		} else if ve := s.validate(m); ve != nil {
			s.sendValidationReject(m, ve)
			s.incrTarget()
		} else {
			s.dispatch(m)
			s.incrTarget()
		}
		s.drainQueue()
	}
}

func (s *Session) incrTarget() { _ = s.store.SetNextTargetSeqNum(s.store.NextTargetSeqNum() + 1) }

func (s *Session) drainQueue() {
	for s.out != nil {
		q, ok := s.queue[s.store.NextTargetSeqNum()]
		if !ok {
			return
		}
		delete(s.queue, s.store.NextTargetSeqNum())
		if q.MsgType() == MsgSequenceReset {
			s.handleSeqReset(q)
			continue
		}
		if ve := s.validate(q); ve != nil {
			s.sendValidationReject(q, ve)
		} else {
			s.dispatch(q)
		}
		s.incrTarget()
	}
}

func (s *Session) validate(m *Message) *ValidationError {
	d := s.cfg.Dictionary
	if s.cfg.ID.BeginString == "FIXT.1.1" && isAdmin(m.MsgType()) && s.cfg.TransportDictionary != nil {
		d = s.cfg.TransportDictionary
	}
	if d == nil {
		return nil
	}
	return d.Validate(m, s.cfg.Validation)
}

// sendValidationReject sends a session-level Reject (35=3) for an invalid message.
func (s *Session) sendValidationReject(m *Message, ve *ValidationError) {
	r := NewMessage(MsgReject)
	if n, err := m.GetInt(TagMsgSeqNum); err == nil {
		r.SetInt(TagRefSeqNum, n)
	}
	if ve.Tag > 0 {
		r.SetInt(371, ve.Tag)
	}
	r.Set(372, m.MsgType())
	r.SetInt(373, ve.Reason)
	r.Set(TagText, ve.Text)
	_ = s.sendLocked(r, true)
}

func (s *Session) handleSeqReset(m *Message) {
	n, err := m.GetInt(TagNewSeqNo)
	if err != nil {
		s.sendReject(m, "Missing NewSeqNo")
		return
	}
	exp := s.store.NextTargetSeqNum()
	if n < exp {
		s.sendReject(m, "Value is incorrect (out of range) for this tag")
		return
	}
	_ = s.store.SetNextTargetSeqNum(n)
}

func (s *Session) sendReject(m *Message, text string) {
	r := NewMessage(MsgReject)
	if n, err := m.GetInt(TagMsgSeqNum); err == nil {
		r.SetInt(TagRefSeqNum, n)
	}
	r.Set(TagText, text)
	_ = s.sendLocked(r, true)
}

func (s *Session) dispatch(m *Message) {
	id := s.cfg.ID
	switch m.MsgType() {
	case MsgLogon:
		hb, err := m.GetInt(TagHeartBtInt)
		if err != nil || hb < 0 {
			s.disconnectLocked()
			return
		}
		if !s.isInitiator {
			s.cfg.HeartBtInt = hb
			reply := NewMessage(MsgLogon)
			reply.SetInt(TagEncryptMethod, 0)
			reply.SetInt(TagHeartBtInt, hb)
			if m.GetString(TagResetSeqNum) == "Y" {
				reply.Set(TagResetSeqNum, "Y")
			}
			_ = s.sendLocked(reply, true)
		}
		s.fromAdmin(m)
		if !s.loggedOn {
			s.loggedOn = true
			s.later(func() { s.app.OnLogon(id) })
		}
	case MsgHeartbeat:
		s.fromAdmin(m)
	case MsgTestRequest:
		hb := NewMessage(MsgHeartbeat)
		hb.Set(TagTestReqID, m.GetString(TagTestReqID))
		_ = s.sendLocked(hb, true)
		s.fromAdmin(m)
	case MsgResendRequest:
		s.fromAdmin(m)
		s.handleResend(m)
	case MsgReject:
		s.fromAdmin(m)
	case MsgLogout:
		s.fromAdmin(m)
		s.sendLogoutLocked("")
		s.disconnectLocked()
	default:
		mm := m
		s.later(func() {
			if err := s.app.FromApp(mm, id); err != nil {
				s.mu.Lock()
				s.sendReject(mm, err.Error())
				s.mu.Unlock()
				s.run()
			}
		})
	}
}

func (s *Session) fromAdmin(m *Message) {
	id := s.cfg.ID
	s.later(func() { _ = s.app.FromAdmin(m, id) })
}

// handleResend replays stored application messages and gap-fills admin ones.
func (s *Session) handleResend(m *Message) {
	begin, err := m.GetInt(TagBeginSeqNo)
	if err != nil {
		return
	}
	end, _ := m.GetInt(TagEndSeqNo)
	last := s.store.NextSenderSeqNum() - 1
	if end == 0 || end > last {
		end = last
	}
	gapStart := 0
	flush := func(upTo int) {
		if gapStart == 0 {
			return
		}
		g := NewMessage(MsgSequenceReset)
		s.header(g)
		g.SetInt(TagMsgSeqNum, gapStart)
		g.Set(TagGapFillFlag, "Y")
		g.SetInt(TagNewSeqNo, upTo)
		g.Set(TagPossDupFlag, "Y")
		g.Set(TagOrigSending, g.GetString(TagSendingTime))
		_ = s.out(g.Bytes())
		gapStart = 0
	}
	for seq := begin; seq <= end; seq++ {
		raws := s.store.Get(seq, seq)
		var orig *Message
		if len(raws) == 1 {
			orig, _ = Parse(raws[0])
		}
		if orig == nil || isAdmin(orig.MsgType()) {
			if gapStart == 0 {
				gapStart = seq
			}
			continue
		}
		flush(seq)
		orig.Set(TagOrigSending, orig.GetString(TagSendingTime))
		orig.Set(TagSendingTime, UTCTimestamp(s.now()))
		orig.Set(TagPossDupFlag, "Y")
		if s.out != nil {
			_ = s.out(orig.Bytes())
		}
	}
	flush(end + 1)
	s.lastSent = s.now()
}

// Tick drives heartbeats and timeouts; call about once per second.
func (s *Session) Tick() {
	s.mu.Lock()
	if in := s.cfg.Schedule.IsSessionTime(s.now()); in != s.inSchedule {
		s.inSchedule = in
		if in {
			_ = s.store.Reset() // new session period starts at sequence number 1
		} else {
			s.sendLogoutLocked("Session end time reached")
			s.disconnectLocked()
		}
	}
	if s.out != nil && s.loggedOn && s.cfg.HeartBtInt > 0 {
		now := s.now()
		hb := time.Duration(s.cfg.HeartBtInt) * time.Second
		if s.testReqID != "" {
			if now.Sub(s.testReqSent) > hb*2 {
				s.disconnectLocked()
			}
		} else if now.Sub(s.lastRecv) > hb+hb/5 {
			s.testReqID = fmt.Sprintf("TEST-%d", now.UnixNano())
			s.testReqSent = now
			t := NewMessage(MsgTestRequest)
			t.Set(TagTestReqID, s.testReqID)
			_ = s.sendLocked(t, true)
		}
		if s.out != nil && now.Sub(s.lastSent) >= hb {
			_ = s.sendLocked(NewMessage(MsgHeartbeat), true)
		}
	}
	s.mu.Unlock()
	s.run()
}
