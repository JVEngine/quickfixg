package fast

import "fmt"

// DecodeAll decodes consecutive messages packed into one buffer (for example
// one UDP datagram) and calls fn for each. msg is reused between calls, so fn
// must copy anything it keeps. It stops at the first error and returns the
// number of messages delivered.
func (d *Decoder) DecodeAll(buf []byte, msg *Message, fn func(*Message) error) (int, error) {
	count := 0
	for len(buf) > 0 {
		n, err := d.Decode(buf, msg)
		if err != nil {
			return count, err
		}
		if n == 0 {
			return count, fmt.Errorf("fast: decoder made no progress")
		}
		if err := fn(msg); err != nil {
			return count, err
		}
		count++
		buf = buf[n:]
	}
	return count, nil
}

// Gap describes missing sequence numbers on a channel: Expected through
// Got-1 were never seen. A Got lower than Expected is a replay or reset.
type Gap struct {
	Expected, Got uint64
}

// Missing returns how many messages were skipped (0 for a replay or reset).
func (g Gap) Missing() uint64 {
	if g.Got <= g.Expected {
		return 0
	}
	return g.Got - g.Expected
}

// Channel decodes one market data channel and watches an application
// sequence field for gaps. A gap means the dictionaries may no longer match
// the sender, so the caller normally resynchronises from a snapshot.
type Channel struct {
	Decoder *Decoder
	// SeqField names the top-level sequence field (default "ApplSeqNum").
	SeqField string
	// OnGap, if set, is called when a sequence number is not the expected next.
	OnGap func(Gap)
	// ResetOn lists template ids (for example Logon) that start a new session:
	// dictionaries and sequence tracking are cleared before decoding them.
	ResetOn map[uint32]bool

	last    uint64
	started bool
	gaps    int
}

func NewChannel(tpls map[uint32]*Template) *Channel {
	return &Channel{Decoder: NewDecoder(tpls), SeqField: "ApplSeqNum"}
}

// Gaps returns how many sequence discontinuities have been observed.
func (c *Channel) Gaps() int { return c.gaps }

// Reset clears dictionary state and sequence tracking, as on a snapshot
// recovery or a new session.
func (c *Channel) Reset() {
	c.Decoder.Reset()
	c.started = false
}

// Handle decodes one message and checks its sequence number.
func (c *Channel) Handle(buf []byte, msg *Message) error {
	if len(c.ResetOn) > 0 {
		if id, ok := c.Decoder.PeekTemplate(buf); ok && c.ResetOn[id] {
			c.Reset()
		}
	}
	if _, err := c.Decoder.Decode(buf, msg); err != nil {
		return err
	}
	v, ok := msg.Get(c.SeqField)
	if !ok || v.Null {
		return nil
	}
	seq := v.U
	if c.started && seq != c.last+1 {
		c.gaps++
		if c.OnGap != nil {
			c.OnGap(Gap{Expected: c.last + 1, Got: seq})
		}
	}
	c.last, c.started = seq, true
	return nil
}
