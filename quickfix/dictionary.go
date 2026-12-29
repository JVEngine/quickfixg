package quickfix

import (
	"embed"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strings"
)

//go:embed spec/*.xml
var specFS embed.FS

type xmlNode struct {
	XMLName  xml.Name
	Name     string    `xml:"name,attr"`
	Required string    `xml:"required,attr"`
	MsgType  string    `xml:"msgtype,attr"`
	MsgCat   string    `xml:"msgcat,attr"`
	Children []xmlNode `xml:",any"`
}

type xmlFix struct {
	Major      string   `xml:"major,attr"`
	Minor      string   `xml:"minor,attr"`
	ServicePck string   `xml:"servicepack,attr"`
	Header     xmlNode  `xml:"header"`
	Trailer    xmlNode  `xml:"trailer"`
	Messages   xmlNode  `xml:"messages"`
	Components xmlNode  `xml:"components"`
	Fields     []xmlFld `xml:"fields>field"`
}

type xmlFld struct {
	Number int      `xml:"number,attr"`
	Name   string   `xml:"name,attr"`
	Type   string   `xml:"type,attr"`
	Values []xmlVal `xml:"value"`
}

type xmlVal struct {
	Enum string `xml:"enum,attr"`
}

// FieldDef describes a field in the dictionary.
type FieldDef struct {
	Tag    int
	Name   string
	Type   string
	Values map[string]bool // nil when any value is allowed
}

// GroupDef is a repeating group; Delimiter is the first field of each entry.
type GroupDef struct {
	CountTag  int
	Required  bool
	Delimiter int
	Layout    *Layout
}

// Layout lists the members of a message, component-flattened.
type Layout struct {
	Fields   map[int]bool // tag -> required
	Groups   map[int]*GroupDef
	Required []int
}

func newLayout() *Layout { return &Layout{Fields: map[int]bool{}, Groups: map[int]*GroupDef{}} }

// MessageDef describes one message type.
type MessageDef struct {
	Name   string
	Type   string
	Admin  bool
	Layout *Layout
}

// DataDictionary is a parsed QuickFIX XML specification.
type DataDictionary struct {
	BeginString string
	Fields      map[int]*FieldDef
	byName      map[string]*FieldDef
	Header      *Layout
	Trailer     *Layout
	Messages    map[string]*MessageDef
}

func withTransportDictionary(app, transport *DataDictionary) *DataDictionary {
	combined := *app
	combined.Fields = make(map[int]*FieldDef, len(app.Fields)+len(transport.Fields))
	combined.byName = make(map[string]*FieldDef, len(app.Fields)+len(transport.Fields))
	for _, d := range []*DataDictionary{transport, app} {
		for tag, field := range d.Fields {
			combined.Fields[tag] = field
			combined.byName[field.Name] = field
		}
	}
	combined.Header = mergeLayouts(transport.Header, app.Header)
	combined.Trailer = mergeLayouts(transport.Trailer, app.Trailer)
	return &combined
}

func mergeLayouts(first, second *Layout) *Layout {
	merged := newLayout()
	required := map[int]bool{}
	for _, layout := range []*Layout{first, second} {
		if layout == nil {
			continue
		}
		for tag, req := range layout.Fields {
			merged.Fields[tag] = merged.Fields[tag] || req
		}
		for _, tag := range layout.Required {
			if !required[tag] {
				merged.Required = append(merged.Required, tag)
				required[tag] = true
			}
		}
		for tag, group := range layout.Groups {
			if _, ok := merged.Groups[tag]; !ok {
				merged.Groups[tag] = group
			}
		}
	}
	return merged
}

// LoadDataDictionary parses a spec from r.
func LoadDataDictionary(r io.Reader) (*DataDictionary, error) {
	var x xmlFix
	if err := xml.NewDecoder(r).Decode(&x); err != nil {
		return nil, fmt.Errorf("parse dictionary: %w", err)
	}
	d := &DataDictionary{Fields: map[int]*FieldDef{}, byName: map[string]*FieldDef{}, Messages: map[string]*MessageDef{}}
	if x.Major == "5" || x.Major == "T" {
		d.BeginString = "FIXT.1.1"
	} else {
		d.BeginString = fmt.Sprintf("FIX.%s.%s", x.Major, x.Minor)
	}
	for _, f := range x.Fields {
		fd := &FieldDef{Tag: f.Number, Name: f.Name, Type: strings.ToUpper(f.Type)}
		if len(f.Values) > 0 {
			fd.Values = map[string]bool{}
			for _, v := range f.Values {
				fd.Values[v.Enum] = true
			}
		}
		d.Fields[f.Number], d.byName[f.Name] = fd, fd
	}
	comps := map[string]xmlNode{}
	for _, c := range x.Components.Children {
		comps[c.Name] = c
	}
	var err error
	if d.Header, err = d.layout(x.Header.Children, comps, 0); err != nil {
		return nil, err
	}
	if d.Trailer, err = d.layout(x.Trailer.Children, comps, 0); err != nil {
		return nil, err
	}
	for _, m := range x.Messages.Children {
		l, err := d.layout(m.Children, comps, 0)
		if err != nil {
			return nil, fmt.Errorf("message %s: %w", m.Name, err)
		}
		d.Messages[m.MsgType] = &MessageDef{Name: m.Name, Type: m.MsgType, Admin: m.MsgCat == "admin", Layout: l}
	}
	return d, nil
}

func (d *DataDictionary) layout(nodes []xmlNode, comps map[string]xmlNode, depth int) (*Layout, error) {
	if depth > 16 {
		return nil, fmt.Errorf("component nesting too deep")
	}
	l := newLayout()
	if err := d.fill(l, nodes, comps, depth, true); err != nil {
		return nil, err
	}
	return l, nil
}

// fill adds nodes to l. req says whether required="Y" is enforced at this level.
func (d *DataDictionary) fill(l *Layout, nodes []xmlNode, comps map[string]xmlNode, depth int, req bool) error {
	for _, n := range nodes {
		required := n.Required == "Y" && req
		switch n.XMLName.Local {
		case "field":
			fd, ok := d.byName[n.Name]
			if !ok {
				return fmt.Errorf("unknown field %q", n.Name)
			}
			l.Fields[fd.Tag] = required
			if required {
				l.Required = append(l.Required, fd.Tag)
			}
		case "component":
			c, ok := comps[n.Name]
			if !ok {
				return fmt.Errorf("unknown component %q", n.Name)
			}
			if depth > 16 {
				return fmt.Errorf("component nesting too deep")
			}
			if err := d.fill(l, c.Children, comps, depth+1, required); err != nil {
				return err
			}
		case "group":
			fd, ok := d.byName[n.Name]
			if !ok {
				return fmt.Errorf("unknown group field %q", n.Name)
			}
			sub, err := d.layout(n.Children, comps, depth+1)
			if err != nil {
				return err
			}
			g := &GroupDef{CountTag: fd.Tag, Required: required, Layout: sub}
			if first := firstTag(d, n.Children, comps, depth); first != 0 {
				g.Delimiter = first
			}
			l.Groups[fd.Tag] = g
			l.Fields[fd.Tag] = required
			if required {
				l.Required = append(l.Required, fd.Tag)
			}
		}
	}
	return nil
}

func firstTag(d *DataDictionary, nodes []xmlNode, comps map[string]xmlNode, depth int) int {
	if len(nodes) == 0 || depth > 16 {
		return 0
	}
	n := nodes[0]
	switch n.XMLName.Local {
	case "field", "group":
		if fd, ok := d.byName[n.Name]; ok {
			return fd.Tag
		}
	case "component":
		if c, ok := comps[n.Name]; ok {
			return firstTag(d, c.Children, comps, depth+1)
		}
	}
	return 0
}

// LoadBuiltin loads an embedded spec by name, e.g. "FIX44".
func LoadBuiltin(name string) (*DataDictionary, error) {
	f, err := specFS.Open("spec/" + name + ".xml")
	if err != nil {
		return nil, fmt.Errorf("unknown builtin dictionary %q", name)
	}
	defer f.Close()
	return LoadDataDictionary(f)
}

// LoadDataDictionaryFile loads a spec from disk.
func LoadDataDictionaryFile(path string) (*DataDictionary, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return LoadDataDictionary(f)
}

// FieldByName looks up a field definition.
func (d *DataDictionary) FieldByName(n string) (*FieldDef, bool) {
	fd, ok := d.byName[n]
	return fd, ok
}
