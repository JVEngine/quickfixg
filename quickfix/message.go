// Package quickfix is a Go implementation of the FIX protocol engine
// modelled after QuickFIX/J: messages, sessions, stores, acceptor/initiator.
package quickfix

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SOH is the FIX field delimiter.
const SOH = '\x01'

// Common tags.
const (
	TagBeginString   = 8
	TagBodyLength    = 9
	TagCheckSum      = 10
	TagMsgSeqNum     = 34
	TagMsgType       = 35
	TagNewSeqNo      = 36
	TagPossDupFlag   = 43
	TagRefSeqNum     = 45
	TagSenderCompID  = 49
	TagSendingTime   = 52
	TagTargetCompID  = 56
	TagText          = 58
	TagBeginSeqNo    = 7
	TagEndSeqNo      = 16
	TagEncryptMethod = 98
	TagHeartBtInt    = 108
	TagTestReqID     = 112
	TagGapFillFlag   = 123
	TagResetSeqNum   = 141
	TagOrigSending   = 122
)

// Message types.
const (
	MsgHeartbeat     = "0"
	MsgTestRequest   = "1"
	MsgResendRequest = "2"
	MsgReject        = "3"
	MsgSequenceReset = "4"
	MsgLogout        = "5"
	MsgLogon         = "A"
)

// Field is a tag/value pair.
type Field struct {
	Tag   int
	Value string
}

// Message is an ordered FIX message. Header/trailer fields are kept in the
// same ordered list; Serialize places them correctly.
type Message struct {
	fields []Field
}

// NewMessage creates a message with the given type.
func NewMessage(msgType string) *Message {
	m := &Message{}
	m.Set(TagMsgType, msgType)
	return m
}

// Set sets (or appends) a field.
func (m *Message) Set(tag int, value string) *Message {
	for i := range m.fields {
		if m.fields[i].Tag == tag {
			m.fields[i].Value = value
			return m
		}
	}
	m.fields = append(m.fields, Field{tag, value})
	return m
}

// SetInt sets an integer field.
func (m *Message) SetInt(tag, v int) *Message { return m.Set(tag, strconv.Itoa(v)) }

// Add appends a field without replacing (for repeating groups).
func (m *Message) Add(tag int, value string) *Message {
	m.fields = append(m.fields, Field{tag, value})
	return m
}

// Get returns a field value.
func (m *Message) Get(tag int) (string, bool) {
	for _, f := range m.fields {
		if f.Tag == tag {
			return f.Value, true
		}
	}
	return "", false
}

// GetString returns the field or "".
func (m *Message) GetString(tag int) string { v, _ := m.Get(tag); return v }

// GetInt returns an integer field.
func (m *Message) GetInt(tag int) (int, error) {
	v, ok := m.Get(tag)
	if !ok {
		return 0, fmt.Errorf("field %d not found", tag)
	}
	return strconv.Atoi(v)
}

// Has reports whether the tag is present.
func (m *Message) Has(tag int) bool { _, ok := m.Get(tag); return ok }

// Remove deletes the tag.
func (m *Message) Remove(tag int) {
	out := m.fields[:0]
	for _, f := range m.fields {
		if f.Tag != tag {
			out = append(out, f)
		}
	}
	m.fields = out
}

// Fields returns a copy of all fields.
func (m *Message) Fields() []Field { return append([]Field(nil), m.fields...) }

// MsgType returns tag 35.
func (m *Message) MsgType() string { return m.GetString(TagMsgType) }

// Clone deep copies the message.
func (m *Message) Clone() *Message { return &Message{fields: m.Fields()} }

func isHeaderTag(t int) bool {
	switch t {
	case TagBeginString, TagBodyLength, TagMsgType, TagSenderCompID, TagTargetCompID,
		TagMsgSeqNum, TagSendingTime, TagPossDupFlag, TagOrigSending:
		return true
	}
	return false
}

// Checksum computes the FIX checksum of data.
func Checksum(data []byte) int {
	sum := 0
	for _, b := range data {
		sum += int(b)
	}
	return sum % 256
}

// Bytes serialises the message with correct BodyLength and CheckSum.
func (m *Message) Bytes() []byte {
	var body bytes.Buffer
	write := func(f Field) {
		body.WriteString(strconv.Itoa(f.Tag))
		body.WriteByte('=')
		body.WriteString(f.Value)
		body.WriteByte(SOH)
	}
	// Header fields in canonical order first (35 leads body).
	for _, t := range []int{TagMsgType, TagSenderCompID, TagTargetCompID, TagMsgSeqNum, TagPossDupFlag, TagOrigSending, TagSendingTime} {
		if v, ok := m.Get(t); ok {
			write(Field{t, v})
		}
	}
	for _, f := range m.fields {
		if isHeaderTag(f.Tag) || f.Tag == TagCheckSum {
			continue
		}
		write(f)
	}
	var out bytes.Buffer
	begin := m.GetString(TagBeginString)
	if begin == "" {
		begin = "FIX.4.4"
	}
	fmt.Fprintf(&out, "8=%s%c9=%d%c", begin, SOH, body.Len(), SOH)
	out.Write(body.Bytes())
	fmt.Fprintf(&out, "10=%03d%c", Checksum(out.Bytes()), SOH)
	return out.Bytes()
}

// String renders with '|' in place of SOH.
func (m *Message) String() string {
	return strings.ReplaceAll(string(m.Bytes()), string(SOH), "|")
}

// Errors returned by Parse.
var (
	ErrIncomplete  = errors.New("incomplete message")
	ErrBadChecksum = errors.New("invalid checksum")
	ErrBadLength   = errors.New("invalid body length")
	ErrMalformed   = errors.New("malformed message")
)

// Parse parses a single complete FIX message, validating BodyLength and CheckSum.
func Parse(raw []byte) (*Message, error) {
	m := &Message{}
	rest := raw
	for len(rest) > 0 {
		i := bytes.IndexByte(rest, SOH)
		if i < 0 {
			return nil, ErrMalformed
		}
		eq := bytes.IndexByte(rest[:i], '=')
		if eq <= 0 {
			return nil, ErrMalformed
		}
		tag, err := strconv.Atoi(string(rest[:eq]))
		if err != nil || tag <= 0 {
			return nil, ErrMalformed
		}
		m.fields = append(m.fields, Field{tag, string(rest[eq+1 : i])})
		rest = rest[i+1:]
	}
	if len(m.fields) < 3 || m.fields[0].Tag != TagBeginString || m.fields[1].Tag != TagBodyLength ||
		m.fields[len(m.fields)-1].Tag != TagCheckSum {
		return nil, ErrMalformed
	}
	cs := len(raw) - 7 // "10=xxx\x01"
	if cs < 0 || !bytes.HasPrefix(raw[cs:], []byte("10=")) {
		return nil, ErrMalformed
	}
	want, err := strconv.Atoi(string(raw[cs+3 : cs+6]))
	if err != nil || Checksum(raw[:cs]) != want {
		return nil, ErrBadChecksum
	}
	bl, err := m.GetInt(TagBodyLength)
	if err != nil {
		return nil, ErrBadLength
	}
	start := bytes.IndexByte(raw, SOH)
	start = start + 1 + bytes.IndexByte(raw[start+1:], SOH) + 1
	if cs-start != bl {
		return nil, ErrBadLength
	}
	return m, nil
}

// Framer extracts complete messages from a byte stream.
// It returns ErrIncomplete if more data is needed.
func Frame(buf []byte) (msg []byte, rest []byte, err error) {
	if len(buf) == 0 {
		return nil, buf, ErrIncomplete
	}
	idx := bytes.Index(buf, []byte("8="))
	if idx < 0 {
		return nil, nil, ErrMalformed
	}
	buf = buf[idx:]
	i := bytes.IndexByte(buf, SOH)
	if i < 0 {
		return nil, buf, ErrIncomplete
	}
	if !bytes.HasPrefix(buf[i+1:], []byte("9=")) {
		if len(buf[i+1:]) < 2 {
			return nil, buf, ErrIncomplete
		}
		return nil, buf[i+1:], ErrMalformed
	}
	j := bytes.IndexByte(buf[i+1:], SOH)
	if j < 0 {
		return nil, buf, ErrIncomplete
	}
	bl, err := strconv.Atoi(string(buf[i+3 : i+1+j]))
	if err != nil || bl < 0 || bl > 1<<24 {
		return nil, buf[i+1:], ErrBadLength
	}
	total := i + 1 + j + 1 + bl + 7
	if len(buf) < total {
		return nil, buf, ErrIncomplete
	}
	return buf[:total], buf[total:], nil
}

// UTCTimestamp formats t as FIX UTCTimestamp.
func UTCTimestamp(t time.Time) string { return t.UTC().Format("20060102-15:04:05.000") }

func parseTime(layout, v string) (time.Time, error) { return time.Parse(layout, v) }
