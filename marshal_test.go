package httpproblem_test

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

// Every assertion in this file compares BYTES. Decoding both sides and
// comparing structures is exactly the test that fails to notice an extension
// member nested where it does not belong, or a member order that drifted.

// ---------------------------------------------------------------------------
// Member order
// ---------------------------------------------------------------------------

func TestMarshalJSONMemberOrderIsFixed(t *testing.T) {
	// The builders are called in an order deliberately different from the
	// output order, and the extensions are inserted unsorted.
	p := (&httpproblem.Problem{}).
		With("zeta", 1).
		WithInstance("/i").
		With("alpha", true).
		WithStatus(400).
		With("-dash", "d").
		WithDetail("D").
		With("Upper", "u").
		WithTitle("T").
		WithType("https://example.com/probs/x")

	const want = `{"type":"https://example.com/probs/x","title":"T","status":400,"detail":"D",` +
		`"instance":"/i","-dash":"d","Upper":"u","alpha":true,"zeta":1}`

	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("member order drifted:\n got %s\nwant %s", got, want)
	}
}

// TestMarshalJSONExtensionsSortByBytes is checklist case C.12: the order is
// ascending byte order, not a locale-aware or case-insensitive "natural" one.
// For '-' (0x2D) < 'Z' (0x5A) < '_' (0x5F) < 'a' (0x61) the two orders differ.
func TestMarshalJSONExtensionsSortByBytes(t *testing.T) {
	p := (&httpproblem.Problem{}).
		With("Z", 1).
		With("a", 2).
		With("_x", 3).
		With("-y", 4)

	const want = `{"type":"about:blank","-y":4,"Z":1,"_x":3,"a":2}`
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("extension members are not sorted by ascending byte order:\n got %s\nwant %s", got, want)
	}
}

func TestMarshalJSONHasNoTrailingNewline(t *testing.T) {
	b := mustMarshal(t, httpproblem.NotFound("d"))
	if strings.HasSuffix(string(b), "\n") {
		t.Errorf("MarshalJSON emitted a trailing newline: %q. Only Write appends one.", b)
	}
	if strings.ContainsAny(string(b), "\n\t") {
		t.Errorf("MarshalJSON emitted whitespace, output must be compact: %q", b)
	}
	if strings.Contains(string(b), `": `) || strings.Contains(string(b), `, "`) {
		t.Errorf("MarshalJSON emitted indentation or spacing, output must be compact: %q", b)
	}
}

// ---------------------------------------------------------------------------
// Conditional emission
// ---------------------------------------------------------------------------

func TestMarshalJSONConditionalEmission(t *testing.T) {
	tests := []struct {
		name string
		p    httpproblem.Problem
		want string
	}{
		{"empty type becomes about:blank", httpproblem.Problem{}, `{"type":"about:blank"}`},
		{"explicit about:blank", httpproblem.Problem{Type: "about:blank"}, `{"type":"about:blank"}`},
		{"own type", httpproblem.Problem{Type: "urn:x"}, `{"type":"urn:x"}`},
		{"empty title is omitted", httpproblem.Problem{Title: ""}, `{"type":"about:blank"}`},
		{"title is emitted", httpproblem.Problem{Title: "T"}, `{"type":"about:blank","title":"T"}`},
		{"zero status is omitted", httpproblem.Problem{Status: 0}, `{"type":"about:blank"}`},
		{"status is emitted", httpproblem.Problem{Status: 404}, `{"type":"about:blank","status":404}`},
		{"empty detail is omitted", httpproblem.Problem{Detail: ""}, `{"type":"about:blank"}`},
		{"detail is emitted", httpproblem.Problem{Detail: "D"}, `{"type":"about:blank","detail":"D"}`},
		{"empty instance is omitted", httpproblem.Problem{Instance: ""}, `{"type":"about:blank"}`},
		{"instance is emitted", httpproblem.Problem{Instance: "/i"}, `{"type":"about:blank","instance":"/i"}`},
		{"nil extensions", httpproblem.Problem{Extensions: nil}, `{"type":"about:blank"}`},
		{"empty extensions map", httpproblem.Problem{Extensions: httpproblem.Extensions{}}, `{"type":"about:blank"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(mustMarshal(t, tc.p)); got != tc.want {
				t.Errorf("json.Marshal(%#v) = %s, want %s", tc.p, got, tc.want)
			}
		})
	}
}

// TestMarshalJSONDoesNotValidateStatusRange is checklist case C.11: rejecting
// an out-of-range status is Validate's job and clamping it is Write's job;
// MarshalJSON writes what it is given.
func TestMarshalJSONDoesNotValidateStatusRange(t *testing.T) {
	tests := []struct {
		status int
		want   string
	}{
		{-5, `{"type":"about:blank","status":-5}`},
		{99, `{"type":"about:blank","status":99}`},
		{600, `{"type":"about:blank","status":600}`},
		{9999, `{"type":"about:blank","status":9999}`},
	}

	for _, tc := range tests {
		p := httpproblem.Problem{Status: tc.status}
		got, err := json.Marshal(p)
		if err != nil {
			t.Errorf("json.Marshal(Problem{Status:%d}) returned %v, want the document unchanged", tc.status, err)
			continue
		}
		if string(got) != tc.want {
			t.Errorf("json.Marshal(Problem{Status:%d}) = %s, want %s", tc.status, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// Escaping
// ---------------------------------------------------------------------------

// TestMarshalJSONEscapingMatchesEncodingJSON pins the escaping to the
// encoding/json default: HTML-significant bytes escaped, non-ASCII literal.
// The golden is the shared conformance fixture, so this test and the
// round-trip suite cannot drift apart.
func TestMarshalJSONEscapingMatchesEncodingJSON(t *testing.T) {
	p := (&httpproblem.Problem{}).
		WithTitle("Ünïcödé y emojis — 🇨🇴").
		WithStatus(400).
		WithDetail("acentuación, ñ, y <script> sin escapar HTML")

	want := string(readFixture(t, "valid_unicode.canonical.json"))
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("escaping does not match encoding/json:\n got %s\nwant %s", got, want)
	}
}

func TestMarshalJSONEscapesLineAndParagraphSeparators(t *testing.T) {
	// The input carries the real code points; the golden carries the \uXXXX
	// escapes that encoding/json produces for them, plus \u0026 for '&'.
	p := (&httpproblem.Problem{}).WithDetail("a\u2028b\u2029c&d")

	const want = `{"type":"about:blank","detail":"a\u2028b\u2029c\u0026d"}`
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("U+2028/U+2029/& escaping:\n got %s\nwant %s", got, want)
	}
}

// TestMarshalJSONEscapesExtensionNamesAndValues checks that member names get
// the same treatment as values: they must go through encoding/json too, not be
// concatenated raw into the buffer.
func TestMarshalJSONEscapesExtensionNamesAndValues(t *testing.T) {
	p := (&httpproblem.Problem{}).With("a<b", "<script>")

	const want = `{"type":"about:blank","a\u003cb":"\u003cscript\u003e"}`
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("extension escaping:\n got %s\nwant %s", got, want)
	}
}

// ---------------------------------------------------------------------------
// Extension values
// ---------------------------------------------------------------------------

type rateLimit struct {
	Limit     int `json:"limit"`
	Remaining int `json:"remaining"`
}

func TestMarshalJSONExtensionValuesUseEncodingJSON(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"struct honours json tags", rateLimit{Limit: 100, Remaining: 0}, `{"limit":100,"remaining":0}`},
		{"pointer to struct", &rateLimit{Limit: 1, Remaining: 2}, `{"limit":1,"remaining":2}`},
		{"slice", []string{"a", "b"}, `["a","b"]`},
		{"map keys are sorted by encoding/json", map[string]int{"b": 2, "a": 1}, `{"a":1,"b":2}`},
		{"nil", nil, `null`},
		{"json.Number keeps its text", json.Number("12345678901234567890"), `12345678901234567890`},
		{"bool", true, `true`},
		{"nested problem", httpproblem.Problem{Status: 404}, `{"type":"about:blank","status":404}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := (&httpproblem.Problem{}).With("x", tc.value)
			want := `{"type":"about:blank","x":` + tc.want + `}`
			if got := string(mustMarshal(t, p)); got != want {
				t.Errorf("With(\"x\", %T):\n got %s\nwant %s", tc.value, got, want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

func TestMarshalJSONRejectsEmptyExtensionName(t *testing.T) {
	p := httpproblem.NotFound("d").With("", "x")

	b, err := json.Marshal(p)
	if err == nil {
		t.Fatalf("json.Marshal = %s, nil; want an error wrapping ErrEmptyMemberName", b)
	}
	if !errors.Is(err, httpproblem.ErrEmptyMemberName) {
		t.Errorf("json.Marshal = %v, want errors.Is(..., ErrEmptyMemberName)", err)
	}
	if !hasMemberError(err, "", httpproblem.ErrEmptyMemberName) {
		t.Errorf("want a *MemberError with Member=%q wrapping ErrEmptyMemberName; got %s", "", describeMemberErrors(err))
	}
	assertNoUsableJSON(t, b)
}

// TestMarshalJSONRejectsReservedExtensionNames is checklist case C.15, one row
// per reserved member, plus the two case variants that must be accepted.
func TestMarshalJSONRejectsReservedExtensionNames(t *testing.T) {
	reserved := []string{
		httpproblem.MemberType,
		httpproblem.MemberTitle,
		httpproblem.MemberStatus,
		httpproblem.MemberDetail,
		httpproblem.MemberInstance,
	}

	for _, name := range reserved {
		t.Run("reserved "+name, func(t *testing.T) {
			p := httpproblem.NotFound("d").With(name, "shadow")
			b, err := json.Marshal(p)
			if err == nil {
				t.Fatalf("json.Marshal with extension %q = %s, nil; want ErrReservedMember", name, b)
			}
			if !errors.Is(err, httpproblem.ErrReservedMember) {
				t.Errorf("json.Marshal with extension %q = %v, want errors.Is(..., ErrReservedMember)", name, err)
			}
			if !hasMemberError(err, name, httpproblem.ErrReservedMember) {
				t.Errorf("want a *MemberError with Member=%q; got %s", name, describeMemberErrors(err))
			}
			assertNoUsableJSON(t, b)
		})
	}

	// Reserved names are compared byte for byte, so these are ordinary
	// extension members.
	for _, name := range []string{"Type", "TYPE", "tYpe", "type ", " type", "types"} {
		t.Run("accepted "+name, func(t *testing.T) {
			p := (&httpproblem.Problem{}).With(name, 1)
			if _, err := json.Marshal(p); err != nil {
				t.Errorf("json.Marshal with extension %q = %v, want nil: only the exact lowercase "+
					"member names are reserved", name, err)
			}
		})
	}
}

type cyclicNode struct {
	Name string      `json:"name"`
	Next *cyclicNode `json:"next,omitempty"`
}

// TestMarshalJSONRejectsUnmarshalableValues is checklist case C.16. Note that
// map[int]string is NOT one of the cases: encoding/json accepts integer map
// keys and renders them as strings, so it would not fail. map[bool]string does.
func TestMarshalJSONRejectsUnmarshalableValues(t *testing.T) {
	cycleA := &cyclicNode{Name: "a"}
	cycleB := &cyclicNode{Name: "b", Next: cycleA}
	cycleA.Next = cycleB

	tests := []struct {
		name  string
		value any
	}{
		{"func", func() {}},
		{"channel", make(chan int)},
		{"NaN", math.NaN()},
		{"positive infinity", math.Inf(1)},
		{"map with non-string keys", map[bool]string{true: "a"}},
		{"pointer cycle", cycleA},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := httpproblem.NotFound("d").With("bad", tc.value)

			b, err := json.Marshal(p)
			if err == nil {
				t.Fatalf("json.Marshal with a %s extension value = %s, nil; want an error", tc.name, b)
			}

			mes := memberErrors(err)
			if len(mes) == 0 {
				t.Fatalf("json.Marshal = %v (%T), want a *MemberError", err, err)
			}
			if mes[0].Member != "bad" {
				t.Errorf("*MemberError.Member = %q, want %q", mes[0].Member, "bad")
			}
			if mes[0].Err == nil {
				t.Error("*MemberError.Err is nil, want the wrapped encoding/json error")
			}
			// The encoding/json failure must stay reachable through the chain,
			// not be flattened into a bare string.
			var ute *json.UnsupportedTypeError
			var uve *json.UnsupportedValueError
			if !errors.As(mes[0].Err, &ute) && !errors.As(mes[0].Err, &uve) {
				t.Errorf("*MemberError.Err = %v (%T), want it to wrap the encoding/json error",
					mes[0].Err, mes[0].Err)
			}
			assertNoUsableJSON(t, b)
		})
	}
}

// assertNoUsableJSON checks the "no partial document" rule: when MarshalJSON
// fails it must not hand back something a caller could mistake for a problem
// document. Returning nil is the obvious implementation; returning a truncated
// buffer is acceptable only because it is not valid JSON.
func assertNoUsableJSON(tb testing.TB, b []byte) {
	tb.Helper()
	if len(b) == 0 {
		return
	}
	if json.Valid(b) {
		tb.Errorf("MarshalJSON returned an error together with a usable document: %s", b)
	}
}
