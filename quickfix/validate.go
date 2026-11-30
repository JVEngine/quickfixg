package quickfix

import (
	"fmt"
	"strconv"
	"strings"
)

// SessionRejectReason codes (FIX tag 373).
const (
	RejectInvalidTagNumber        = 0
	RejectRequiredTagMissing      = 1
	RejectTagNotDefinedForMsg     = 2
	RejectUndefinedTag            = 3
	RejectTagWithoutValue         = 4
	RejectValueOutOfRange         = 5
	RejectIncorrectDataFormat     = 6
	RejectInvalidMsgType          = 11
	RejectTagAppearsMoreThanOnce  = 13
	RejectTagSpecifiedOutOfOrder  = 14
	RejectIncorrectGroupDelimiter = 15
	RejectIncorrectNumInGroup     = 16
)

// ValidationError describes why a message failed validation.
type ValidationError struct {
	Reason int
	Tag    int
	Text   string
}

func (e *ValidationError) Error() string { return e.Text }

func verr(reason, tag int, format string, a ...any) *ValidationError {
	return &ValidationError{Reason: reason, Tag: tag, Text: fmt.Sprintf(format, a...)}
}

// ValidationSettings control which checks run (mirrors QuickFIX/J flags).
type ValidationSettings struct {
	CheckRequiredFields    bool // ValidateIncomingMessage required-field checks
	CheckFieldValues       bool // enum value checks
	CheckFieldFormats      bool // data type checks
	AllowUnknownMsgFields  bool // AllowUnknownMsgFields=Y
	CheckUserDefinedFields bool // reject tags >= 5000 not in dictionary when true
}

// DefaultValidation enables all checks except unknown-field tolerance.
func DefaultValidation() ValidationSettings {
	return ValidationSettings{CheckRequiredFields: true, CheckFieldValues: true, CheckFieldFormats: true, CheckUserDefinedFields: true}
}

var stdHeader = map[int]bool{8: true, 9: true, 35: true, 49: true, 56: true, 34: true, 52: true, 43: true, 97: true, 122: true,
	115: true, 128: true, 90: true, 91: true, 50: true, 142: true, 57: true, 143: true, 116: true, 144: true, 129: true, 145: true,
	627: true, 628: true, 629: true, 630: true, 212: true, 213: true, 347: true, 1128: true, 1129: true, 1156: true}
var stdTrailer = map[int]bool{93: true, 89: true, 10: true}

// Validate checks msg against the dictionary.
func (d *DataDictionary) Validate(msg *Message, vs ValidationSettings) *ValidationError {
	mt := msg.MsgType()
	def, ok := d.Messages[mt]
	if !ok {
		return verr(RejectInvalidMsgType, TagMsgType, "Invalid MsgType (%s)", mt)
	}
	fields := msg.fields
	pos := 0
	hdrFields := d.Header.Fields
	inHeader := func(t int) bool {
		if len(hdrFields) == 0 {
			return stdHeader[t]
		}
		_, ok := hdrFields[t]
		return ok
	}
	// header
	seen := map[int]bool{}
	for pos < len(fields) && inHeader(fields[pos].Tag) {
		t := fields[pos].Tag
		if seen[t] {
			return verr(RejectTagAppearsMoreThanOnce, t, "Tag appears more than once")
		}
		seen[t] = true
		if err := d.checkValue(fields[pos], vs); err != nil {
			return err
		}
		pos++
		if g := d.Header.Groups[t]; g != nil {
			var err *ValidationError
			if pos, err = d.group(fields, pos, g, fields[pos-1].Value, vs); err != nil {
				return err
			}
		}
	}
	if vs.CheckRequiredFields {
		for _, t := range d.Header.Required {
			if !seen[t] {
				return verr(RejectRequiredTagMissing, t, "Required tag missing")
			}
		}
	}
	// body
	var err *ValidationError
	bodyEnd := len(fields)
	for i := pos; i < len(fields); i++ {
		if stdTrailer[fields[i].Tag] && !(def.Layout.Fields[fields[i].Tag]) {
			bodyEnd = i
			break
		}
	}
	if pos, err = d.scope(fields[:bodyEnd], pos, def.Layout, nil, vs, false); err != nil {
		return err
	}
	// trailer
	for ; pos < len(fields); pos++ {
		t := fields[pos].Tag
		if _, ok := d.Fields[t]; !ok && !stdTrailer[t] {
			return verr(RejectInvalidTagNumber, t, "Invalid tag number")
		}
		if len(d.Trailer.Fields) > 0 {
			if _, ok := d.Trailer.Fields[t]; !ok {
				return verr(RejectTagNotDefinedForMsg, t, "Tag not defined for this message type")
			}
		} else if !stdTrailer[t] {
			return verr(RejectTagNotDefinedForMsg, t, "Tag not defined for this message type")
		}
	}
	return nil
}

// scope validates fields for one message body or one group entry.
// When delim is non-nil the scope is a group entry and ends at an unknown tag or the delimiter.
func (d *DataDictionary) scope(fields []Field, pos int, l *Layout, delim *int, vs ValidationSettings, entry bool) (int, *ValidationError) {
	seen := map[int]bool{}
	for pos < len(fields) {
		f := fields[pos]
		if entry {
			if _, in := l.Fields[f.Tag]; !in {
				break
			}
			if len(seen) > 0 && f.Tag == *delim {
				break
			}
		}
		fd, defined := d.Fields[f.Tag]
		if !defined {
			if vs.AllowUnknownMsgFields || (!vs.CheckUserDefinedFields && f.Tag >= 5000) {
				pos++
				continue
			}
			return pos, verr(RejectInvalidTagNumber, f.Tag, "Invalid tag number")
		}
		_ = fd
		if _, in := l.Fields[f.Tag]; !in && !vs.AllowUnknownMsgFields {
			if stdHeader[f.Tag] {
				return pos, verr(RejectTagSpecifiedOutOfOrder, f.Tag, "Tag specified out of required order")
			}
			return pos, verr(RejectTagNotDefinedForMsg, f.Tag, "Tag not defined for this message type")
		}
		if seen[f.Tag] {
			return pos, verr(RejectTagAppearsMoreThanOnce, f.Tag, "Tag appears more than once")
		}
		seen[f.Tag] = true
		if err := d.checkValue(f, vs); err != nil {
			return pos, err
		}
		pos++
		if g := l.Groups[f.Tag]; g != nil {
			var err *ValidationError
			if pos, err = d.group(fields, pos, g, f.Value, vs); err != nil {
				return pos, err
			}
		}
	}
	if vs.CheckRequiredFields {
		for _, t := range l.Required {
			if !seen[t] {
				return pos, verr(RejectRequiredTagMissing, t, "Required tag missing")
			}
		}
	}
	return pos, nil
}

func (d *DataDictionary) group(fields []Field, pos int, g *GroupDef, count string, vs ValidationSettings) (int, *ValidationError) {
	n, err := strconv.Atoi(count)
	if err != nil || n < 0 {
		return pos, verr(RejectIncorrectDataFormat, g.CountTag, "Incorrect data format for NumInGroup")
	}
	entries := 0
	for pos < len(fields) && g.Delimiter != 0 && fields[pos].Tag == g.Delimiter {
		var e *ValidationError
		delim := g.Delimiter
		if pos, e = d.scope(fields, pos, g.Layout, &delim, vs, true); e != nil {
			return pos, e
		}
		entries++
	}
	if n > 0 && entries == 0 && pos < len(fields) {
		if _, in := g.Layout.Fields[fields[pos].Tag]; in {
			return pos, verr(RejectIncorrectGroupDelimiter, fields[pos].Tag, "The first field in a repeating group must be the delimiter")
		}
	}
	if entries != n {
		return pos, verr(RejectIncorrectNumInGroup, g.CountTag, "Incorrect NumInGroup count for repeating group")
	}
	return pos, nil
}

func (d *DataDictionary) checkValue(f Field, vs ValidationSettings) *ValidationError {
	fd, ok := d.Fields[f.Tag]
	if !ok {
		return nil
	}
	if f.Value == "" {
		return verr(RejectTagWithoutValue, f.Tag, "Tag specified without a value")
	}
	if vs.CheckFieldFormats && !validFormat(fd.Type, f.Value) {
		return verr(RejectIncorrectDataFormat, f.Tag, "Incorrect data format for value")
	}
	if vs.CheckFieldValues && fd.Values != nil {
		for _, v := range strings.Fields(f.Value) {
			if !fd.Values[v] {
				return verr(RejectValueOutOfRange, f.Tag, "Value is incorrect (out of range) for this tag")
			}
			if fd.Type != "MULTIPLEVALUESTRING" && fd.Type != "MULTIPLESTRINGVALUE" && fd.Type != "MULTIPLECHARVALUE" {
				break
			}
		}
	}
	return nil
}

func validFormat(typ, v string) bool {
	switch typ {
	case "INT", "LENGTH", "SEQNUM", "NUMINGROUP", "DAYOFMONTH", "TAGNUM":
		_, err := strconv.Atoi(v)
		return err == nil
	case "FLOAT", "PRICE", "QTY", "AMT", "PERCENTAGE", "PRICEOFFSET", "QUANTITY":
		if strings.ContainsAny(v, "eE+ ") {
			return false
		}
		_, err := strconv.ParseFloat(v, 64)
		return err == nil
	case "CHAR":
		return len(v) == 1
	case "BOOLEAN":
		return v == "Y" || v == "N"
	case "UTCTIMESTAMP":
		return validTime(v, "20060102-15:04:05", true)
	case "UTCTIMEONLY", "TIME":
		return validTime(v, "15:04:05", true)
	case "UTCDATEONLY", "UTCDATE", "LOCALMKTDATE":
		return validTime(v, "20060102", false)
	}
	return true
}

func validTime(v, layout string, frac bool) bool {
	base := v
	if frac {
		if i := strings.IndexByte(v, '.'); i >= 0 {
			base = v[:i]
			if f := v[i+1:]; len(f) == 0 || len(f) > 12 || strings.Trim(f, "0123456789") != "" {
				return false
			}
		}
	}
	_, err := parseTime(layout, base)
	return err == nil
}
