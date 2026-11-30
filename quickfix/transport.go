package quickfix

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

func serve(conn net.Conn, pre *Session, resolve func(first *Message) *Session) {
	defer conn.Close()
	var wmu sync.Mutex
	write := func(b []byte) error {
		wmu.Lock()
		defer wmu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := conn.Write(b)
		return err
	}
	var sess *Session
	if pre != nil {
		sess = pre
		sess.Connected(write, func() { conn.Close() })
		defer sess.Disconnected()
	}
	var buf []byte
	tmp := make([]byte, 4096)
	for {
		n, err := conn.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for {
				raw, rest, ferr := Frame(buf)
				if errors.Is(ferr, ErrIncomplete) {
					break
				}
				buf = append([]byte(nil), rest...)
				if ferr != nil {
					continue
				}
				if sess == nil {
					m, perr := Parse(raw)
					if perr != nil || m.MsgType() != MsgLogon {
						return
					}
					if sess = resolve(m); sess == nil {
						return
					}
					sess.Connected(write, func() { conn.Close() })
					defer sess.Disconnected()
				}
				sess.HandleBytes(raw)
			}
		}
		if err != nil {
			return
		}
	}
}

func ticker(stop <-chan struct{}, sessions func() []*Session) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			for _, s := range sessions() {
				s.Tick()
			}
		}
	}
}

func storeFor(c SessionConfig) (MessageStore, error) {
	if c.FileStorePath == "" {
		return NewMemoryStore(), nil
	}
	return NewFileStore(fmt.Sprintf("%s/%s-%s-%s.store", c.FileStorePath, c.ID.BeginString, c.ID.SenderCompID, c.ID.TargetCompID))
}

// Acceptor listens for inbound FIX connections.
type Acceptor struct {
	mu       sync.Mutex
	sessions map[SessionID]*Session
	listener net.Listener
	stop     chan struct{}
	wg       sync.WaitGroup
}

// NewAcceptor builds an acceptor for all acceptor sessions in settings.
func NewAcceptor(app Application, settings *SessionSettings) (*Acceptor, error) {
	cfgs, err := settings.Configs()
	if err != nil {
		return nil, err
	}
	a := &Acceptor{sessions: map[SessionID]*Session{}, stop: make(chan struct{})}
	for _, c := range cfgs {
		if c.ConnectionType != "acceptor" {
			continue
		}
		st, err := storeFor(c)
		if err != nil {
			return nil, err
		}
		a.sessions[c.ID] = NewSession(c, app, st)
		if a.addrOf(cfgs) == "" {
			return nil, errors.New("no accept address")
		}
	}
	if len(a.sessions) == 0 {
		return nil, errors.New("no acceptor sessions configured")
	}
	l, err := net.Listen("tcp", a.addrOf(cfgs))
	if err != nil {
		return nil, err
	}
	for _, c := range cfgs {
		if c.ConnectionType == "acceptor" && c.TLS != nil {
			l = tls.NewListener(l, c.TLS)
			break
		}
	}
	a.listener = l
	return a, nil
}

func (a *Acceptor) addrOf(cfgs []SessionConfig) string {
	for _, c := range cfgs {
		if c.ConnectionType == "acceptor" {
			return c.AcceptAddress
		}
	}
	return ""
}

// Addr returns the listening address.
func (a *Acceptor) Addr() net.Addr { return a.listener.Addr() }

// Session returns a session by ID.
func (a *Acceptor) Session(id SessionID) *Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[id]
}

// Start begins accepting connections in the background.
func (a *Acceptor) Start() {
	list := func() []*Session {
		a.mu.Lock()
		defer a.mu.Unlock()
		out := make([]*Session, 0, len(a.sessions))
		for _, s := range a.sessions {
			out = append(out, s)
		}
		return out
	}
	a.wg.Add(2)
	go func() { defer a.wg.Done(); ticker(a.stop, list) }()
	go func() {
		defer a.wg.Done()
		for {
			c, err := a.listener.Accept()
			if err != nil {
				return
			}
			a.wg.Add(1)
			go func() {
				defer a.wg.Done()
				serve(c, nil, func(m *Message) *Session {
					id := SessionID{m.GetString(TagBeginString), m.GetString(TagTargetCompID), m.GetString(TagSenderCompID)}
					s := a.Session(id)
					if s == nil || s.IsLoggedOn() {
						return nil // unknown or duplicate session
					}
					return s
				})
			}()
		}
	}()
}

// Stop closes the listener and logs out sessions.
func (a *Acceptor) Stop() {
	close(a.stop)
	a.listener.Close()
	a.mu.Lock()
	for _, s := range a.sessions {
		s.Logout("")
		s.mu.Lock()
		s.disconnectLocked()
		s.mu.Unlock()
		s.run()
	}
	a.mu.Unlock()
	a.wg.Wait()
	for _, s := range a.sessions {
		s.store.Close()
	}
}

// Initiator connects out to counterparties, reconnecting on failure.
type Initiator struct {
	sessions []*Session
	stop     chan struct{}
	wg       sync.WaitGroup
	once     sync.Once
}

// NewInitiator builds an initiator for all initiator sessions.
func NewInitiator(app Application, settings *SessionSettings) (*Initiator, error) {
	cfgs, err := settings.Configs()
	if err != nil {
		return nil, err
	}
	i := &Initiator{stop: make(chan struct{})}
	for _, c := range cfgs {
		if c.ConnectionType != "initiator" {
			continue
		}
		st, err := storeFor(c)
		if err != nil {
			return nil, err
		}
		i.sessions = append(i.sessions, NewSession(c, app, st))
	}
	if len(i.sessions) == 0 {
		return nil, errors.New("no initiator sessions configured")
	}
	return i, nil
}

// Sessions returns the managed sessions.
func (i *Initiator) Sessions() []*Session { return i.sessions }

// Start launches connection loops.
func (i *Initiator) Start() {
	i.wg.Add(1)
	go func() { defer i.wg.Done(); ticker(i.stop, func() []*Session { return i.sessions }) }()
	for _, s := range i.sessions {
		s := s
		i.wg.Add(1)
		go func() {
			defer i.wg.Done()
			for {
				c, err := dial(s.cfg)
				if err == nil {
					serveInitiator(c, s)
				}
				select {
				case <-i.stop:
					return
				case <-time.After(time.Duration(s.cfg.ReconnectInterval) * time.Second):
				}
			}
		}()
	}
}

func serveInitiator(conn net.Conn, s *Session) {
	serve(conn, s, nil)
}

// Stop disconnects everything.
func (i *Initiator) Stop() {
	i.once.Do(func() { close(i.stop) })
	for _, s := range i.sessions {
		s.Logout("")
		s.mu.Lock()
		s.disconnectLocked()
		s.mu.Unlock()
		s.run()
	}
	i.wg.Wait()
	for _, s := range i.sessions {
		s.store.Close()
	}
}

func dial(c SessionConfig) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second}
	if c.TLS == nil {
		return d.Dial("tcp", c.SocketAddress)
	}
	cfg := c.TLS.Clone()
	if cfg.ServerName == "" {
		host, _, err := net.SplitHostPort(c.SocketAddress)
		if err != nil {
			return nil, err
		}
		cfg.ServerName = host
	}
	return tls.DialWithDialer(d, "tcp", c.SocketAddress, cfg)
}
