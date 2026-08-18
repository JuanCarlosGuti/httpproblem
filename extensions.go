package httpproblem

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
)

// Reserved member names. RFC 9457 section 3.2 forbids extension members from
// shadowing them.
const (
	MemberType     = "type"
	MemberTitle    = "title"
	MemberStatus   = "status"
	MemberDetail   = "detail"
	MemberInstance = "instance"
)

// Sentinel errors. Compare with errors.Is; do not match on message text.
var (
	// ErrReservedMember means an extension member name collides with one of
	// the five standard members.
	ErrReservedMember = errors.New("httpproblem: extension name is a reserved member")

	// ErrEmptyMemberName means an extension member name is the empty string.
	ErrEmptyMemberName = errors.New("httpproblem: extension name is empty")

	// ErrInvalidStatus means the status member is neither zero nor in the
	// 100-599 range.
	ErrInvalidStatus = errors.New("httpproblem: status outside the 100-599 range")

	// ErrWrongType means a standard member carried an unexpected JSON type.
	ErrWrongType = errors.New("httpproblem: member has an unexpected JSON type")

	// ErrNotAnObject means the document being decoded, or the value handed to
	// [Problem.WithExtensions], is not a JSON object.
	ErrNotAnObject = errors.New("httpproblem: document is not a JSON object")

	// ErrMemberNotFound means the requested extension member is absent.
	ErrMemberNotFound = errors.New("httpproblem: extension member not found")

	// ErrNilProblem means a nil *Problem, or a nil error, was passed to a
	// writer.
	ErrNilProblem = errors.New("httpproblem: nil problem")
)

// MemberError locates a sentinel on a concrete member of the document.
type MemberError struct {
	// Member is the member name, for example "status" or "invalid-params".
	Member string
	// Err is one of the Err* sentinels, or a wrapped encoding/json error.
	Err error
}

// Error formats as: httpproblem: member "<name>": <underlying message>.
func (e *MemberError) Error() string {
	msg := "<nil>"
	if e.Err != nil {
		msg = e.Err.Error()
	}
	return "httpproblem: member " + strconv.Quote(e.Member) + ": " + msg
}

// Unwrap returns Err.
func (e *MemberError) Unwrap() error { return e.Err }

// IsReservedMember reports whether name is one of the five standard members.
// The comparison is byte for byte: "Type" and "TYPE" are ordinary extension
// member names.
func IsReservedMember(name string) bool {
	switch name {
	case MemberType, MemberTitle, MemberStatus, MemberDetail, MemberInstance:
		return true
	default:
		return false
	}
}

// Extensions holds the extension members of a problem, keyed by member name.
//
// Values are marshalled with encoding/json, so any type that json.Marshal
// accepts is allowed. When a document is decoded, numeric values become
// json.Number so that the original text is preserved exactly.
//
// All methods are safe to call on a nil map.
type Extensions map[string]any

// Clone returns a copy of the map. The values are shared, not deep-copied.
// Cloning nil returns nil.
func (e Extensions) Clone() Extensions {
	if e == nil {
		return nil
	}
	clone := make(Extensions, len(e))
	for name, value := range e {
		clone[name] = value
	}
	return clone
}

// Names returns the member names sorted in ascending byte order. It returns
// nil for an empty or nil map.
func (e Extensions) Names() []string {
	if len(e) == 0 {
		return nil
	}
	names := make([]string, 0, len(e))
	for name := range e {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Decode decodes the member named name into dst, which must be a non-nil
// pointer, by round-tripping the stored value through encoding/json.
//
// It returns [ErrMemberNotFound] when the member is absent, and a
// *[MemberError] wrapping the encoding/json failure when the value does not
// fit dst.
func (e Extensions) Decode(name string, dst any) error {
	value, ok := e[name]
	if !ok {
		return &MemberError{Member: name, Err: ErrMemberNotFound}
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		return &MemberError{Member: name, Err: err}
	}
	if err := json.Unmarshal(encoded, dst); err != nil {
		return &MemberError{Member: name, Err: err}
	}
	return nil
}

// Validate reports every member name defect, joined with errors.Join, or nil.
func (e Extensions) Validate() error {
	var found []error
	for _, name := range e.Names() {
		switch {
		case name == "":
			found = append(found, &MemberError{Member: name, Err: ErrEmptyMemberName})
		case IsReservedMember(name):
			found = append(found, &MemberError{Member: name, Err: ErrReservedMember})
		}
	}
	return errors.Join(found...)
}
