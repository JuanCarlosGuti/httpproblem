package httpproblem_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

// ---------------------------------------------------------------------------
// Receiver handling
// ---------------------------------------------------------------------------

// TestUnmarshalNullDocumentLeavesReceiverIntact is checklist case D.17. It is
// run against an already populated receiver, because against a zero value it
// could not fail.
func TestUnmarshalNullDocumentLeavesReceiverIntact(t *testing.T) {
	p := httpproblem.NotFound("original detail").With("k", "v")
	before := string(mustMarshal(t, p))

	if err := p.UnmarshalJSON([]byte(`null`)); err != nil {
		t.Fatalf("UnmarshalJSON(null) = %v, want nil", err)
	}

	if got := string(mustMarshal(t, p)); got != before {
		t.Errorf("UnmarshalJSON(null) modified the receiver:\n got %s\nwant %s", got, before)
	}
}

// TestUnmarshalResetsReceiver is checklist case D.18, the classic hand-written
// UnmarshalJSON bug: decoding must replace, never merge.
func TestUnmarshalResetsReceiver(t *testing.T) {
	p := httpproblem.NotFound("stale detail").
		WithInstance("/stale").
		With("stale", "yes").
		WithCause(errors.New("stale cause"))

	if err := json.Unmarshal([]byte(`{"type":"urn:new","status":409}`), p); err != nil {
		t.Fatalf("json.Unmarshal = %v, want nil", err)
	}

	if p.Title != "" {
		t.Errorf("Title = %q after decoding a document without a title, want %q (the receiver was not reset)", p.Title, "")
	}
	if p.Detail != "" {
		t.Errorf("Detail = %q, want %q (the receiver was not reset)", p.Detail, "")
	}
	if p.Instance != "" {
		t.Errorf("Instance = %q, want %q (the receiver was not reset)", p.Instance, "")
	}
	if _, ok := p.Extensions["stale"]; ok {
		t.Errorf("Extensions still carries the stale member: %v", p.Extensions)
	}
	if p.Extensions != nil {
		t.Errorf("Extensions = %v, want nil for a document with no extension members", p.Extensions)
	}
	if p.Unwrap() != nil {
		t.Errorf("Unwrap() = %v, want nil: decoding must reset the cause too", p.Unwrap())
	}
	if p.Type != "urn:new" || p.Status != 409 {
		t.Errorf("decoded Type=%q Status=%d, want %q and 409", p.Type, p.Status, "urn:new")
	}
}

// ---------------------------------------------------------------------------
// "type" normalisation, the only one applied on the way in
// ---------------------------------------------------------------------------

func TestUnmarshalTypeNormalisation(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		want string
	}{
		{"absent becomes about:blank", `{"status":404}`, httpproblem.TypeAboutBlank},
		{"null becomes about:blank", `{"type":null,"status":404}`, httpproblem.TypeAboutBlank},
		// An explicit empty string is preserved: it is not the same thing as
		// an absent member, and normalising it would erase what the peer sent.
		{"empty string is preserved", `{"type":"","status":404}`, ""},
		{"explicit about:blank", `{"type":"about:blank"}`, httpproblem.TypeAboutBlank},
		{"own type", `{"type":"urn:x"}`, "urn:x"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := mustUnmarshal(t, []byte(tc.doc))
			if p.Type != tc.want {
				t.Errorf("decoding %s gave Type = %q, want %q", tc.doc, p.Type, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Wrong JSON types
// ---------------------------------------------------------------------------

// TestUnmarshalWrongTypes is checklist case D.20: one row per standard member
// and per wrong JSON type. Both the sentinel and the Member field are checked;
// checking only the sentinel would not catch a decoder that reports every
// failure against the wrong member name.
func TestUnmarshalWrongTypes(t *testing.T) {
	stringMembers := []string{
		httpproblem.MemberType,
		httpproblem.MemberTitle,
		httpproblem.MemberDetail,
		httpproblem.MemberInstance,
	}
	wrongValues := map[string]string{
		"number":  `42`,
		"float":   `4.5`,
		"bool":    `true`,
		"array":   `["a"]`,
		"object":  `{"a":1}`,
		"integer": `0`,
	}

	for _, member := range stringMembers {
		for kind, value := range wrongValues {
			t.Run(member+" as "+kind, func(t *testing.T) {
				doc := `{"` + member + `":` + value + `}`
				var p httpproblem.Problem
				err := json.Unmarshal([]byte(doc), &p)
				if err == nil {
					t.Fatalf("decoding %s = nil error, want ErrWrongType", doc)
				}
				if !errors.Is(err, httpproblem.ErrWrongType) {
					t.Errorf("decoding %s = %v, want errors.Is(..., ErrWrongType)", doc, err)
				}
				if !hasMemberError(err, member, httpproblem.ErrWrongType) {
					t.Errorf("decoding %s: want *MemberError{Member:%q}; got %s", doc, member, describeMemberErrors(err))
				}
			})
		}
	}

	statusValues := map[string]string{
		"string":     `"404"`,
		"fractional": `404.5`,
		"bool":       `true`,
		"array":      `[404]`,
		"object":     `{"code":404}`,
		// A number too large for an int is a wrong type, not a range problem.
		"out of int range": `1e30`,
	}
	for kind, value := range statusValues {
		t.Run("status as "+kind, func(t *testing.T) {
			doc := `{"status":` + value + `}`
			var p httpproblem.Problem
			err := json.Unmarshal([]byte(doc), &p)
			if err == nil {
				t.Fatalf("decoding %s = nil error, want ErrWrongType", doc)
			}
			if !errors.Is(err, httpproblem.ErrWrongType) {
				t.Errorf("decoding %s = %v, want errors.Is(..., ErrWrongType)", doc, err)
			}
			if !hasMemberError(err, httpproblem.MemberStatus, httpproblem.ErrWrongType) {
				t.Errorf("decoding %s: want *MemberError{Member:\"status\"}; got %s", doc, describeMemberErrors(err))
			}
		})
	}
}

// TestUnmarshalNullIsTreatedAsAbsent is checklist case D.21.
func TestUnmarshalNullIsTreatedAsAbsent(t *testing.T) {
	const doc = `{"type":null,"title":null,"status":null,"detail":null,"instance":null}`

	p := mustUnmarshal(t, []byte(doc))

	if p.Type != httpproblem.TypeAboutBlank {
		t.Errorf("Type = %q, want %q (a null type is absent, and absent means about:blank)", p.Type, httpproblem.TypeAboutBlank)
	}
	if p.Title != "" {
		t.Errorf("Title = %q, want %q", p.Title, "")
	}
	if p.Status != 0 {
		t.Errorf("Status = %d, want 0", p.Status)
	}
	if p.Detail != "" {
		t.Errorf("Detail = %q, want %q", p.Detail, "")
	}
	if p.Instance != "" {
		t.Errorf("Instance = %q, want %q", p.Instance, "")
	}
	// A null standard member is not an extension member either.
	if p.Extensions != nil {
		t.Errorf("Extensions = %v, want nil: null standard members must not leak into the extensions", p.Extensions)
	}
}

// TestUnmarshalDoesNotCheckStatusRange is checklist case D.22.
func TestUnmarshalDoesNotCheckStatusRange(t *testing.T) {
	for _, status := range []int{-5, 0, 99, 600, 9999} {
		doc := `{"status":` + itoa(status) + `}`
		p := mustUnmarshal(t, []byte(doc))
		if p.Status != status {
			t.Errorf("decoding %s gave Status = %d, want %d: the range is Validate's business", doc, p.Status, status)
		}
	}
}

// ---------------------------------------------------------------------------
// Document shape
// ---------------------------------------------------------------------------

func TestUnmarshalRejectsNonObjects(t *testing.T) {
	docs := map[string]string{
		"array":  `[1,2]`,
		"string": `"x"`,
		"number": `42`,
		"bool":   `true`,
	}

	for name, doc := range docs {
		t.Run(name, func(t *testing.T) {
			var p httpproblem.Problem
			err := json.Unmarshal([]byte(doc), &p)
			if err == nil {
				t.Fatalf("decoding %s = nil error, want ErrNotAnObject", doc)
			}
			if !errors.Is(err, httpproblem.ErrNotAnObject) {
				t.Errorf("decoding %s = %v, want errors.Is(..., ErrNotAnObject)", doc, err)
			}
		})
	}
}

// TestUnmarshalMalformedJSONIsNotASentinel is checklist case D.23: syntax
// errors belong to encoding/json and must not be relabelled as ErrNotAnObject.
func TestUnmarshalMalformedJSONIsNotASentinel(t *testing.T) {
	// UnmarshalJSON is called directly rather than through json.Unmarshal:
	// json.Unmarshal validates the syntax before it ever reaches the method, so
	// going through it would test encoding/json instead of this package.
	for _, doc := range []string{`{"type":"about:blank",}`, `{`, `{"a":}`, ``} {
		var p httpproblem.Problem
		err := p.UnmarshalJSON([]byte(doc))
		if err == nil {
			t.Errorf("decoding %q = nil error, want a syntax error", doc)
			continue
		}
		if errors.Is(err, httpproblem.ErrNotAnObject) {
			t.Errorf("decoding %q = %v, want a *json.SyntaxError rather than ErrNotAnObject", doc, err)
		}
		var syntax *json.SyntaxError
		if !errors.As(err, &syntax) {
			t.Errorf("decoding %q = %v (%T), want a *json.SyntaxError", doc, err, err)
		}
	}
}

// TestUnmarshalDuplicateMembers is checklist case D.24: encoding/json semantics,
// last one wins.
func TestUnmarshalDuplicateMembers(t *testing.T) {
	p := mustUnmarshal(t, []byte(`{"status":404,"status":500,"k":"first","k":"last","title":"a","title":"b"}`))

	if p.Status != 500 {
		t.Errorf("Status = %d, want 500: with duplicate members the last one wins", p.Status)
	}
	if p.Title != "b" {
		t.Errorf("Title = %q, want %q", p.Title, "b")
	}
	if got := p.Extensions["k"]; got != "last" {
		t.Errorf("Extensions[\"k\"] = %v, want %q", got, "last")
	}
}

// ---------------------------------------------------------------------------
// Extension member decoding
// ---------------------------------------------------------------------------

// TestUnmarshalNumbersAreJSONNumber is checklist case D.25 and the guard for
// DECISIONES.md decision 2. The TYPE is asserted, not just the value: a float64
// carrying 3 would compare equal to 3 in too many spellings.
func TestUnmarshalNumbersAreJSONNumber(t *testing.T) {
	p := mustUnmarshal(t, []byte(`{"n":3,"obj":{"deep":7},"arr":[1,{"deeper":9}]}`))

	assertJSONNumber := func(what string, v any, want string) {
		t.Helper()
		switch n := v.(type) {
		case json.Number:
			if n.String() != want {
				t.Errorf("%s = json.Number(%q), want json.Number(%q)", what, n.String(), want)
			}
		case float64:
			t.Errorf("%s decoded to float64(%v); the decoder must use json.Number so that "+
				"large integers and long decimals survive the round trip", what, n)
		default:
			t.Errorf("%s has type %T, want json.Number", what, v)
		}
	}

	assertJSONNumber(`Extensions["n"]`, p.Extensions["n"], "3")

	obj, ok := p.Extensions["obj"].(map[string]any)
	if !ok {
		t.Fatalf("Extensions[\"obj\"] has type %T, want map[string]any", p.Extensions["obj"])
	}
	assertJSONNumber(`Extensions["obj"]["deep"]`, obj["deep"], "7")

	arr, ok := p.Extensions["arr"].([]any)
	if !ok {
		t.Fatalf("Extensions[\"arr\"] has type %T, want []any", p.Extensions["arr"])
	}
	if len(arr) != 2 {
		t.Fatalf("len(Extensions[\"arr\"]) = %d, want 2", len(arr))
	}
	assertJSONNumber(`Extensions["arr"][0]`, arr[0], "1")
	nested, ok := arr[1].(map[string]any)
	if !ok {
		t.Fatalf("Extensions[\"arr\"][1] has type %T, want map[string]any", arr[1])
	}
	assertJSONNumber(`Extensions["arr"][1]["deeper"]`, nested["deeper"], "9")
}

func TestUnmarshalExtensionValueKinds(t *testing.T) {
	p := mustUnmarshal(t, []byte(`{"s":"x","b":true,"a":[1,"two"],"o":{"k":"v"},"z":null}`))

	if got, want := p.Extensions["s"], any("x"); got != want {
		t.Errorf("Extensions[\"s\"] = %#v, want %#v", got, want)
	}
	if got, want := p.Extensions["b"], any(true); got != want {
		t.Errorf("Extensions[\"b\"] = %#v, want %#v", got, want)
	}
	if _, ok := p.Extensions["a"].([]any); !ok {
		t.Errorf("Extensions[\"a\"] has type %T, want []any", p.Extensions["a"])
	}
	if _, ok := p.Extensions["o"].(map[string]any); !ok {
		t.Errorf("Extensions[\"o\"] has type %T, want map[string]any", p.Extensions["o"])
	}
}

// TestUnmarshalWithoutExtensionsLeavesNilMap is checklist case D.26: nil, not
// an empty map, so that reflect.DeepEqual on two equivalent problems holds.
func TestUnmarshalWithoutExtensionsLeavesNilMap(t *testing.T) {
	for _, doc := range []string{
		`{"type":"about:blank"}`,
		`{"type":"about:blank","title":"Not Found","status":404,"detail":"d","instance":"/i"}`,
		`{}`,
	} {
		p := mustUnmarshal(t, []byte(doc))
		if p.Extensions != nil {
			t.Errorf("decoding %s left Extensions = %#v, want nil", doc, p.Extensions)
		}
	}
}

// TestUnmarshalNullExtensionKeepsTheKey is checklist case D.27: "present and
// null" is not "absent", and the two-value map form is the only way to tell.
func TestUnmarshalNullExtensionKeepsTheKey(t *testing.T) {
	p := mustUnmarshal(t, []byte(`{"x":null}`))

	if len(p.Extensions) != 1 {
		t.Fatalf("len(Extensions) = %d, want 1; got %#v", len(p.Extensions), p.Extensions)
	}
	v, ok := p.Extensions["x"]
	if !ok {
		t.Fatal("Extensions has no key \"x\"; a null extension member must keep its key")
	}
	if v != nil {
		t.Errorf("Extensions[\"x\"] = %#v, want nil", v)
	}
}

// ---------------------------------------------------------------------------
// Structural equality
// ---------------------------------------------------------------------------

func TestUnmarshalProducesComparableProblems(t *testing.T) {
	const doc = `{"type":"about:blank","title":"Not Found","status":404,"balance":30}`

	a := mustUnmarshal(t, []byte(doc))
	b := mustUnmarshal(t, []byte(doc))

	if !reflect.DeepEqual(a, b) {
		t.Errorf("two decodes of the same document are not DeepEqual:\n a = %#v\n b = %#v", a, b)
	}
}

func TestUnmarshalThroughJSONUnmarshalOnAValue(t *testing.T) {
	// json.Unmarshal always receives a pointer, so the pointer receiver is the
	// right one; this simply pins that the public path works.
	var p httpproblem.Problem
	if err := json.Unmarshal(readFixture(t, "valid_about_blank_full.json"), &p); err != nil {
		t.Fatalf("json.Unmarshal = %v, want nil", err)
	}
	if p.Status != 404 || p.Instance != "/requests/9f2c" {
		t.Errorf("decoded %#v, want Status 404 and Instance /requests/9f2c", p)
	}
}
