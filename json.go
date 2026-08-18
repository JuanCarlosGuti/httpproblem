package httpproblem

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
)

// MarshalJSON implements json.Marshaler.
//
// Member order is fixed and deterministic: type, title, status, detail,
// instance, then the extension members sorted in ascending byte order. The
// output has no trailing newline.
//
// Emission rules:
//
//   - "type" is always present. An empty Type is written as about:blank.
//   - "title", "detail" and "instance" are present only when non-empty.
//   - "status" is present only when non-zero. It is not range-checked here;
//     use [Problem.Validate] for that.
//   - Extension members are written at the root of the object.
//
// It returns a *[MemberError] when an extension name is empty or reserved,
// when an extension value cannot be marshalled, or when a previous
// [Problem.WithExtensions] call failed.
//
// The receiver is a value so that both Problem and *Problem marshal correctly.
func (p Problem) MarshalJSON() ([]byte, error) {
	if p.deferred != nil {
		return nil, p.deferred
	}

	// Every name is checked before a single byte is emitted, so a failure can
	// never hand back a half-written document.
	names := p.Extensions.Names()
	for _, name := range names {
		switch {
		case name == "":
			return nil, &MemberError{Member: name, Err: ErrEmptyMemberName}
		case IsReservedMember(name):
			return nil, &MemberError{Member: name, Err: ErrReservedMember}
		}
	}

	var buf bytes.Buffer
	buf.WriteByte('{')

	typ := p.Type
	if typ == "" {
		typ = TypeAboutBlank
	}
	writeMember(&buf, MemberType, encodeString(typ))
	if p.Title != "" {
		writeMember(&buf, MemberTitle, encodeString(p.Title))
	}
	if p.Status != 0 {
		writeMember(&buf, MemberStatus, strconv.AppendInt(nil, int64(p.Status), 10))
	}
	if p.Detail != "" {
		writeMember(&buf, MemberDetail, encodeString(p.Detail))
	}
	if p.Instance != "" {
		writeMember(&buf, MemberInstance, encodeString(p.Instance))
	}

	for _, name := range names {
		value, err := json.Marshal(p.Extensions[name])
		if err != nil {
			return nil, &MemberError{Member: name, Err: err}
		}
		writeMember(&buf, name, value)
	}

	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// writeMember appends `"name":value` to buf, with a separating comma when buf
// already holds a member. buf always starts with the opening brace, so a
// length above one means something has been written.
//
// The name goes through encoding/json like any value: an extension member may
// be named anything, including something that needs escaping.
func writeMember(buf *bytes.Buffer, name string, value []byte) {
	if buf.Len() > 1 {
		buf.WriteByte(',')
	}
	buf.Write(encodeString(name))
	buf.WriteByte(':')
	buf.Write(value)
}

// encodeString returns the JSON encoding of s. Marshalling a string cannot
// fail, so the error is dropped on purpose and the escaping stays exactly the
// one of encoding/json.
func encodeString(s string) []byte {
	encoded, err := json.Marshal(s)
	if err != nil { // unreachable: encoding a string never fails
		panic("httpproblem: encoding a string member failed: " + err.Error())
	}
	return encoded
}

// UnmarshalJSON implements json.Unmarshaler.
//
// The receiver is reset first, so decoding never merges into previous content.
// Decoding the JSON literal null leaves the receiver untouched and returns nil.
//
// Rules:
//
//   - A document that is not a JSON object yields [ErrNotAnObject].
//   - An absent "type" member sets Type to about:blank. This is the only
//     normalisation applied on the way in.
//   - "type", "title", "detail" and "instance" must be JSON strings or null;
//     anything else yields a *[MemberError] wrapping [ErrWrongType]. A null is
//     treated as absent.
//   - "status" must be a JSON number with no fractional part, fitting in an
//     int, or null. Anything else yields a *[MemberError] wrapping
//     [ErrWrongType]. The range is not checked here.
//   - Every other member goes into Extensions, with numbers decoded as
//     json.Number and JSON null decoded as a nil value. When there are no
//     extension members, Extensions is left nil.
//   - Duplicate member names follow encoding/json: the last one wins.
func (p *Problem) UnmarshalJSON(data []byte) error {
	// Unmarshalling into a RawMessage validates the whole document, so a
	// syntax error stays the *json.SyntaxError of the standard library instead
	// of being relabelled as one of this package's sentinels.
	var document json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}

	document = bytes.TrimSpace(document)
	if isJSONNull(document) {
		return nil
	}
	if document[0] != '{' {
		return ErrNotAnObject
	}

	var members map[string]json.RawMessage
	if err := json.Unmarshal(document, &members); err != nil {
		return err
	}

	*p = Problem{}

	// An absent or null "type" is the one member normalised on the way in.
	if raw, ok := members[MemberType]; !ok || isJSONNull(raw) {
		p.Type = TypeAboutBlank
	}

	for _, m := range []struct {
		name string
		dst  *string
	}{
		{MemberType, &p.Type},
		{MemberTitle, &p.Title},
		{MemberDetail, &p.Detail},
		{MemberInstance, &p.Instance},
	} {
		if err := decodeStringMember(members, m.name, m.dst); err != nil {
			return err
		}
	}
	if err := decodeStatusMember(members, &p.Status); err != nil {
		return err
	}

	for name, raw := range members {
		if IsReservedMember(name) {
			continue
		}
		var value any
		if err := decodeWithNumbers(raw, &value); err != nil {
			return &MemberError{Member: name, Err: err}
		}
		if p.Extensions == nil {
			p.Extensions = make(Extensions, len(members))
		}
		p.Extensions[name] = value
	}

	return nil
}

// decodeStringMember decodes a standard member that must hold a JSON string.
// An absent member, and a null one, leave dst alone.
func decodeStringMember(members map[string]json.RawMessage, name string, dst *string) error {
	raw, ok := members[name]
	if !ok || isJSONNull(raw) {
		return nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return &MemberError{Member: name, Err: ErrWrongType}
	}
	*dst = value
	return nil
}

// decodeStatusMember decodes the "status" member, which must hold a JSON
// number with no fractional part that fits in an int. The 100-599 range is
// [Problem.Validate]'s business, not the decoder's.
func decodeStatusMember(members map[string]json.RawMessage, dst *int) error {
	raw, ok := members[MemberStatus]
	if !ok || isJSONNull(raw) {
		return nil
	}

	wrongType := &MemberError{Member: MemberStatus, Err: ErrWrongType}

	var value any
	if err := decodeWithNumbers(raw, &value); err != nil {
		return wrongType
	}
	number, ok := value.(json.Number)
	if !ok {
		return wrongType
	}
	status, err := number.Int64()
	if err != nil || status < math.MinInt || status > math.MaxInt {
		return wrongType
	}

	*dst = int(status)
	return nil
}

// decodeWithNumbers decodes data into dst with json.Number in place of
// float64, so that the text of every number survives the round trip. See
// DECISIONES.md, decision 2.
func decodeWithNumbers(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(dst)
}

// objectMembers returns the members of the JSON object v encodes to, decoded
// the same way a received document would be. It returns [ErrNotAnObject] when
// v encodes to anything else.
func objectMembers(v any) (map[string]any, error) {
	encoded, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	encoded = bytes.TrimSpace(encoded)
	if len(encoded) == 0 || encoded[0] != '{' {
		return nil, ErrNotAnObject
	}

	members := make(map[string]any)
	if err := decodeWithNumbers(encoded, &members); err != nil {
		return nil, err
	}
	return members, nil
}

// isJSONNull reports whether raw is the JSON literal null.
func isJSONNull(raw []byte) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}
