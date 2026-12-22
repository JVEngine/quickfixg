package fast

import "strings"

// Error describes a failure while decoding or encoding a message. It unwraps
// to the underlying cause, so errors.Is(err, ops.ErrMissingValue) and similar
// checks keep working.
type Error struct {
	Template   string   // template name, empty if not yet known
	TemplateID uint32   // template id, 0 if not yet known
	Path       []string // field names from the message root to the failing field
	Offset     int      // decoder only: byte offset into the input where decoding stopped
	Err        error
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("fast: ")
	if e.Template != "" {
		b.WriteString("template ")
		b.WriteString(e.Template)
		b.WriteString(": ")
	}
	if len(e.Path) > 0 {
		b.WriteString("field ")
		b.WriteString(strings.Join(e.Path, "."))
		b.WriteString(": ")
	}
	b.WriteString(e.Err.Error())
	return b.String()
}

func (e *Error) Unwrap() error { return e.Err }

// fieldErr prepends name to the path of err, creating an Error if needed.
func fieldErr(name string, err error) error {
	if fe, ok := err.(*Error); ok {
		fe.Path = append([]string{name}, fe.Path...)
		return fe
	}
	return &Error{Path: []string{name}, Err: err}
}

// withTemplate fills in template details on a field error.
func withTemplate(err error, tpl *Template, offset int) error {
	if err == nil {
		return nil
	}
	fe, ok := err.(*Error)
	if !ok {
		fe = &Error{Err: err}
	}
	fe.Template, fe.TemplateID, fe.Offset = tpl.Name, tpl.ID, offset
	return fe
}
