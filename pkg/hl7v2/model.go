package hl7v2

import (
	"errors"
	"fmt"
	"strings"
)

// MaxMessageBytes bounds the maximum accepted HL7 v2 ER7 payload size (10 MiB).
const MaxMessageBytes = 10 * 1024 * 1024

var (
	// ErrEmptyMessage indicates an empty or whitespace-only HL7 v2 payload.
	ErrEmptyMessage = errors.New("hl7v2: empty message")
	// ErrMessageTooLarge indicates an HL7 v2 payload exceeding MaxMessageBytes.
	ErrMessageTooLarge = errors.New("hl7v2: message exceeds maximum size limit")
	// ErrMissingMSH indicates the message does not start with an MSH segment header.
	ErrMissingMSH = errors.New("hl7v2: message must begin with MSH segment")
	// ErrInvalidDelimiters indicates malformed or colliding MSH-1/MSH-2 encoding characters.
	ErrInvalidDelimiters = errors.New("hl7v2: invalid MSH encoding characters")
	// ErrInvalidSegment indicates a segment with a malformed 3-character segment ID.
	ErrInvalidSegment = errors.New("hl7v2: invalid segment identifier")
)

// Delimiters holds the five HL7 v2 ER7 delimiter characters declared in MSH-1 and MSH-2.
type Delimiters struct {
	Field        byte // default '|'
	Component    byte // default '^'
	Repetition   byte // default '~'
	Escape       byte // default '\'
	Subcomponent byte // default '&'
}

// DefaultDelimiters returns standard HL7 v2 ER7 delimiters (|^~\&).
func DefaultDelimiters() Delimiters {
	return Delimiters{
		Field:        '|',
		Component:    '^',
		Repetition:   '~',
		Escape:       '\\',
		Subcomponent: '&',
	}
}

// EncodingChars returns the 4-character MSH-2 string (e.g. "^~\&").
func (d Delimiters) EncodingChars() string {
	return string([]byte{d.Component, d.Repetition, d.Escape, d.Subcomponent})
}

func (d Delimiters) withDefaults() Delimiters {
	def := DefaultDelimiters()
	if d.Field == 0 {
		d.Field = def.Field
	}
	if d.Component == 0 {
		d.Component = def.Component
	}
	if d.Repetition == 0 {
		d.Repetition = def.Repetition
	}
	if d.Escape == 0 {
		d.Escape = def.Escape
	}
	if d.Subcomponent == 0 {
		d.Subcomponent = def.Subcomponent
	}
	return d
}

func validateDelimiters(d Delimiters) error {
	chars := []byte{d.Field, d.Component, d.Repetition, d.Escape, d.Subcomponent}
	seen := make(map[byte]struct{}, len(chars))
	for _, c := range chars {
		if c < 0x21 || c > 0x7E {
			return fmt.Errorf("%w: non-printable ASCII delimiter 0x%02X", ErrInvalidDelimiters, c)
		}
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			return fmt.Errorf("%w: alphanumeric delimiter %q is not allowed", ErrInvalidDelimiters, c)
		}
		if _, dup := seen[c]; dup {
			return fmt.Errorf("%w: duplicate delimiter %q", ErrInvalidDelimiters, c)
		}
		seen[c] = struct{}{}
	}
	return nil
}

// Component represents a single HL7 v2 component containing 1..N unescaped subcomponents.
type Component struct {
	Subcomponents []string
}

// Value returns the primary (1st) subcomponent value.
func (c Component) Value() string {
	if len(c.Subcomponents) == 0 {
		return ""
	}
	return c.Subcomponents[0]
}

// Sub returns the 1-based subcomponent value.
func (c Component) Sub(idx int) string {
	if idx < 1 || idx > len(c.Subcomponents) {
		return ""
	}
	return c.Subcomponents[idx-1]
}

// Repetition represents a single repetition of an HL7 v2 field containing 1..N components.
type Repetition struct {
	Components []Component
}

// Value returns the first component's first subcomponent.
func (r Repetition) Value() string {
	return r.Comp(1)
}

// Comp returns the 1-based component's primary value.
func (r Repetition) Comp(idx int) string {
	if idx < 1 || idx > len(r.Components) {
		return ""
	}
	return r.Components[idx-1].Value()
}

// Sub returns the 1-based component and 1-based subcomponent value.
func (r Repetition) Sub(compIdx, subIdx int) string {
	if compIdx < 1 || compIdx > len(r.Components) {
		return ""
	}
	return r.Components[compIdx-1].Sub(subIdx)
}

// FormatJoined renders all non-empty components/subcomponents for plain text display.
func (r Repetition) FormatJoined(d Delimiters) string {
	d = d.withDefaults()
	compStrs := make([]string, len(r.Components))
	for i, c := range r.Components {
		compStrs[i] = strings.Join(c.Subcomponents, string(d.Subcomponent))
	}
	return strings.TrimRight(strings.Join(compStrs, string(d.Component)), string(d.Component))
}

// Field represents an HL7 v2 segment field containing 0..N repetitions.
type Field struct {
	Repetitions []Repetition
}

// IsEmpty reports whether all repetitions/components/subcomponents in the field are empty.
func (f Field) IsEmpty() bool {
	for _, rep := range f.Repetitions {
		for _, comp := range rep.Components {
			for _, sub := range comp.Subcomponents {
				if sub != "" {
					return false
				}
			}
		}
	}
	return true
}

// Value returns the first repetition's first component value.
func (f Field) Value() string {
	if len(f.Repetitions) == 0 {
		return ""
	}
	return f.Repetitions[0].Value()
}

// Comp returns the 1-based component of the first repetition.
func (f Field) Comp(compIdx int) string {
	if len(f.Repetitions) == 0 {
		return ""
	}
	return f.Repetitions[0].Comp(compIdx)
}

// Sub returns the 1-based component and 1-based subcomponent of the first repetition.
func (f Field) Sub(compIdx, subIdx int) string {
	if len(f.Repetitions) == 0 {
		return ""
	}
	return f.Repetitions[0].Sub(compIdx, subIdx)
}

// Segment represents a parsed HL7 v2 segment (such as MSH, PID, PV1, ORC, OBR, OBX, RXA).
// Fields is 0-indexed internally, while Field(seq) and Get(...) use standard 1-based HL7 v2
// field numbering (including MSH where MSH-1 is "|" and MSH-2 is "^~\&").
type Segment struct {
	Name   string
	Fields []Field
}

// Field returns the 1-based HL7 v2 field (e.g. seg.Field(3) is MSH-3 or PID-3).
func (s *Segment) Field(seq int) Field {
	if s == nil || seq < 1 || seq > len(s.Fields) {
		return Field{}
	}
	return s.Fields[seq-1]
}

// Get returns the unescaped value at 1-based (field, repetition, component, subcomponent).
func (s *Segment) Get(fieldSeq, repIdx, compIdx, subIdx int) string {
	if s == nil || fieldSeq < 1 || fieldSeq > len(s.Fields) {
		return ""
	}
	f := s.Fields[fieldSeq-1]
	if repIdx < 1 || repIdx > len(f.Repetitions) {
		return ""
	}
	return f.Repetitions[repIdx-1].Sub(compIdx, subIdx)
}

// Val is shorthand for s.Get(fieldSeq, 1, compIdx, 1).
func (s *Segment) Val(fieldSeq, compIdx int) string {
	return s.Get(fieldSeq, 1, compIdx, 1)
}

// Str is shorthand for s.Get(fieldSeq, 1, 1, 1).
func (s *Segment) Str(fieldSeq int) string {
	return s.Get(fieldSeq, 1, 1, 1)
}

// Message represents a parsed HL7 v2.x ER7 message.
type Message struct {
	Delimiters Delimiters
	Segments   []*Segment
}

// Segment returns the first segment matching name (e.g. "MSH", "PID", "PV1"), or nil.
func (m *Message) Segment(name string) *Segment {
	if m == nil {
		return nil
	}
	for _, seg := range m.Segments {
		if seg.Name == name {
			return seg
		}
	}
	return nil
}

// SegmentsByName returns all segments matching name in message order.
func (m *Message) SegmentsByName(name string) []*Segment {
	if m == nil {
		return nil
	}
	var out []*Segment
	for _, seg := range m.Segments {
		if seg.Name == name {
			out = append(out, seg)
		}
	}
	return out
}

// MessageType returns MSH-9.1 (message code, e.g. "ADT"), MSH-9.2 (trigger event, e.g. "A01"),
// and MSH-9.3 (message structure, e.g. "ADT_A01").
func (m *Message) MessageType() (code, trigger, structure string) {
	msh := m.Segment("MSH")
	if msh == nil {
		return "", "", ""
	}
	code = strings.TrimSpace(msh.Val(9, 1))
	trigger = strings.TrimSpace(msh.Val(9, 2))
	structure = strings.TrimSpace(msh.Val(9, 3))
	if trigger == "" && strings.Contains(code, "_") {
		parts := strings.SplitN(code, "_", 2)
		code, trigger = parts[0], parts[1]
	}
	return code, trigger, structure
}

// ControlID returns MSH-10 (Message Control ID).
func (m *Message) ControlID() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Str(10))
	}
	return ""
}

// ProcessingID returns MSH-11.1 (e.g. "P", "T", "D").
func (m *Message) ProcessingID() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Val(11, 1))
	}
	return ""
}

// Version returns MSH-12.1 (e.g. "2.5.1").
func (m *Message) Version() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Val(12, 1))
	}
	return ""
}

// SendingApplication returns MSH-3.1.
func (m *Message) SendingApplication() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Val(3, 1))
	}
	return ""
}

// SendingFacility returns MSH-4.1.
func (m *Message) SendingFacility() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Val(4, 1))
	}
	return ""
}

// ReceivingApplication returns MSH-5.1.
func (m *Message) ReceivingApplication() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Val(5, 1))
	}
	return ""
}

// ReceivingFacility returns MSH-6.1.
func (m *Message) ReceivingFacility() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Val(6, 1))
	}
	return ""
}

// MessageDateTime returns MSH-7.1 raw timestamp string.
func (m *Message) MessageDateTime() string {
	if msh := m.Segment("MSH"); msh != nil {
		return strings.TrimSpace(msh.Val(7, 1))
	}
	return ""
}
