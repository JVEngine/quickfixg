package quickfix

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// SessionID identifies a session.
type SessionID struct {
	BeginString  string
	SenderCompID string
	TargetCompID string
}

func (s SessionID) String() string {
	return fmt.Sprintf("%s:%s->%s", s.BeginString, s.SenderCompID, s.TargetCompID)
}

// Reverse returns the counter-party's ID.
func (s SessionID) Reverse() SessionID {
	return SessionID{s.BeginString, s.TargetCompID, s.SenderCompID}
}

// SessionSettings holds [DEFAULT] and [SESSION] sections of a QuickFIX config.
type SessionSettings struct {
	Defaults map[string]string
	Sessions []map[string]string
}

// ParseSettings reads the QuickFIX/J configuration file format.
func ParseSettings(r io.Reader) (*SessionSettings, error) {
	s := &SessionSettings{Defaults: map[string]string{}}
	var cur map[string]string
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch strings.ToUpper(line) {
		case "[DEFAULT]":
			cur = s.Defaults
			continue
		case "[SESSION]":
			cur = map[string]string{}
			s.Sessions = append(s.Sessions, cur)
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || cur == nil {
			return nil, fmt.Errorf("settings line %d: invalid %q", n, line)
		}
		cur[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return s, nil
}

// Get returns a session value falling back to defaults.
func (s *SessionSettings) Get(idx int, key string) (string, bool) {
	if v, ok := s.Sessions[idx][key]; ok {
		return v, true
	}
	v, ok := s.Defaults[key]
	return v, ok
}

// SessionConfig is the resolved config of one session.
type SessionConfig struct {
	ID                SessionID
	HeartBtInt        int
	ResetOnLogon      bool
	SocketAddress     string // initiator: host:port to connect
	AcceptAddress     string // acceptor: host:port to listen
	ReconnectInterval int
	ConnectionType    string
	FileStorePath     string
	TLS               *tls.Config     // nil means plain TCP
	Schedule          *Schedule       // nil means always active
	Dictionary        *DataDictionary // nil disables validation
	Validation        ValidationSettings
}

// Configs resolves all sessions.
func (s *SessionSettings) Configs() ([]SessionConfig, error) {
	var out []SessionConfig
	for i := range s.Sessions {
		g := func(k string) string { v, _ := s.Get(i, k); return v }
		c := SessionConfig{
			ID:             SessionID{g("BeginString"), g("SenderCompID"), g("TargetCompID")},
			ConnectionType: g("ConnectionType"),
			ResetOnLogon:   g("ResetOnLogon") == "Y",
			FileStorePath:  g("FileStorePath"),
			HeartBtInt:     30, ReconnectInterval: 30,
		}
		if c.ID.BeginString == "" || c.ID.SenderCompID == "" || c.ID.TargetCompID == "" {
			return nil, fmt.Errorf("session %d: BeginString, SenderCompID and TargetCompID required", i)
		}
		if v := g("HeartBtInt"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("session %d: bad HeartBtInt %q", i, v)
			}
			c.HeartBtInt = n
		}
		if v := g("ReconnectInterval"); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				c.ReconnectInterval = n
			}
		}
		var err error
		if c.Schedule, err = ParseSchedule(g); err != nil {
			return nil, fmt.Errorf("session %d: %w", i, err)
		}
		if err := c.loadDictionary(g); err != nil {
			return nil, fmt.Errorf("session %d: %w", i, err)
		}
		if c.TLS, err = tlsConfig(g, c.ConnectionType == "acceptor"); err != nil {
			return nil, fmt.Errorf("session %d: %w", i, err)
		}
		switch c.ConnectionType {
		case "initiator":
			c.SocketAddress = g("SocketConnectHost") + ":" + g("SocketConnectPort")
		case "acceptor":
			host := g("SocketAcceptHost")
			c.AcceptAddress = host + ":" + g("SocketAcceptPort")
		default:
			return nil, fmt.Errorf("session %d: ConnectionType must be initiator or acceptor", i)
		}
		out = append(out, c)
	}
	return out, nil
}

var builtinByBegin = map[string]string{"FIX.4.0": "FIX40", "FIX.4.1": "FIX41", "FIX.4.2": "FIX42", "FIX.4.3": "FIX43", "FIX.4.4": "FIX44"}

// loadDictionary honours UseDataDictionary, DataDictionary, AllowUnknownMsgFields,
// ValidateFieldsHaveValues, ValidateIncomingMessage and CheckRequiredFields-style flags.
func (c *SessionConfig) loadDictionary(g func(string) string) error {
	c.Validation = DefaultValidation()
	if g("AllowUnknownMsgFields") == "Y" {
		c.Validation.AllowUnknownMsgFields = true
	}
	if g("ValidateUserDefinedFields") == "N" {
		c.Validation.CheckUserDefinedFields = false
	}
	if g("ValidateIncomingMessage") == "N" || g("UseDataDictionary") == "N" {
		return nil
	}
	var err error
	switch name := g("DataDictionary"); {
	case name == "":
		b, ok := builtinByBegin[c.ID.BeginString]
		if !ok {
			return nil // e.g. FIXT.1.1 needs an explicit DataDictionary
		}
		c.Dictionary, err = LoadBuiltin(b)
	case strings.HasSuffix(strings.ToLower(name), ".xml"):
		c.Dictionary, err = LoadDataDictionaryFile(name)
	default:
		c.Dictionary, err = LoadBuiltin(name)
	}
	return err
}

// tlsConfig builds a TLS config from SocketUseSSL, SocketCertFile, SocketKeyFile,
// SocketCAFile, NeedClientAuth and SocketServerName. TLS 1.2 is the minimum version.
func tlsConfig(g func(string) string, acceptor bool) (*tls.Config, error) {
	if g("SocketUseSSL") != "Y" {
		return nil, nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: g("SocketServerName")}
	if cf, kf := g("SocketCertFile"), g("SocketKeyFile"); cf != "" || kf != "" {
		cert, err := tls.LoadX509KeyPair(cf, kf)
		if err != nil {
			return nil, fmt.Errorf("load TLS key pair: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	} else if acceptor {
		return nil, fmt.Errorf("SocketUseSSL=Y on an acceptor requires SocketCertFile and SocketKeyFile")
	}
	if ca := g("SocketCAFile"); ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificates found in %s", ca)
		}
		cfg.RootCAs, cfg.ClientCAs = pool, pool
	}
	if acceptor && g("NeedClientAuth") == "Y" {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return cfg, nil
}
