package httpproblem_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

// ---------------------------------------------------------------------------
// IsReservedMember
// ---------------------------------------------------------------------------

func TestIsReservedMember(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"type", true},
		{"title", true},
		{"status", true},
		{"detail", true},
		{"instance", true},

		// Case-sensitive, byte-for-byte comparison.
		{"Type", false},
		{"TYPE", false},
		{"Title", false},
		{"STATUS", false},
		{"", false},
		{" type", false},
		{"type ", false},
		{"types", false},
		{"traceId", false},
		{"invalid-params", false},
	}

	for _, tc := range tests {
		if got := httpproblem.IsReservedMember(tc.name); got != tc.want {
			t.Errorf("IsReservedMember(%q) = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestReservedMemberConstants(t *testing.T) {
	// The constants are the names the RFC defines; a typo here would silently
	// disable the collision checks everywhere else.
	pairs := []struct {
		got, want string
	}{
		{httpproblem.MemberType, "type"},
		{httpproblem.MemberTitle, "title"},
		{httpproblem.MemberStatus, "status"},
		{httpproblem.MemberDetail, "detail"},
		{httpproblem.MemberInstance, "instance"},
		{httpproblem.TypeAboutBlank, "about:blank"},
		{httpproblem.MediaType, "application/problem+json"},
		{httpproblem.TraceIDMember, "traceId"},
		{httpproblem.InvalidParamsMember, "invalid-params"},
	}
	for _, p := range pairs {
		if p.got != p.want {
			t.Errorf("constant = %q, want %q", p.got, p.want)
		}
	}
}

// ---------------------------------------------------------------------------
// Nil-map safety
// ---------------------------------------------------------------------------

// TestExtensionsMethodsAreNilSafe is checklist case A.4: nothing may panic on
// the nil map, and Clone/Names must return nil rather than empty values.
func TestExtensionsMethodsAreNilSafe(t *testing.T) {
	var e httpproblem.Extensions

	if got := e.Clone(); got != nil {
		t.Errorf("Extensions(nil).Clone() = %#v, want nil", got)
	}
	if got := e.Names(); got != nil {
		t.Errorf("Extensions(nil).Names() = %#v, want nil", got)
	}
	if err := e.Validate(); err != nil {
		t.Errorf("Extensions(nil).Validate() = %v, want nil", err)
	}

	var dst string
	err := e.Decode("anything", &dst)
	if !errors.Is(err, httpproblem.ErrMemberNotFound) {
		t.Errorf("Extensions(nil).Decode = %v, want errors.Is(..., ErrMemberNotFound)", err)
	}
}

func TestExtensionsEmptyMapBehavesLikeNil(t *testing.T) {
	e := httpproblem.Extensions{}

	if got := e.Names(); got != nil {
		t.Errorf("Extensions{}.Names() = %#v, want nil for an empty map", got)
	}
	if err := e.Validate(); err != nil {
		t.Errorf("Extensions{}.Validate() = %v, want nil", err)
	}
}

// ---------------------------------------------------------------------------
// Clone
// ---------------------------------------------------------------------------

func TestExtensionsClone(t *testing.T) {
	original := httpproblem.Extensions{"a": 1, "b": []int{1, 2}}
	clone := original.Clone()

	if !reflect.DeepEqual(original, clone) {
		t.Errorf("Clone() = %#v, want %#v", clone, original)
	}

	// The map is independent...
	clone["c"] = 3
	if _, exists := original["c"]; exists {
		t.Error("Clone() returned the same map: writing to the clone changed the original")
	}

	// ...but the values are shared, by design.
	shared := original["b"].([]int)
	shared[0] = 99
	if got := clone["b"].([]int)[0]; got != 99 {
		t.Errorf("clone[\"b\"][0] = %d, want 99: Clone is documented as shallow in the values", got)
	}
}

// ---------------------------------------------------------------------------
// Names
// ---------------------------------------------------------------------------

func TestExtensionsNamesSortByBytes(t *testing.T) {
	e := httpproblem.Extensions{"a": 1, "Z": 2, "_x": 3, "-y": 4, "B": 5}

	want := []string{"-y", "B", "Z", "_x", "a"}
	if got := e.Names(); !reflect.DeepEqual(got, want) {
		t.Errorf("Names() = %v, want %v (ascending byte order, not case-insensitive order)", got, want)
	}
}

// ---------------------------------------------------------------------------
// Decode
// ---------------------------------------------------------------------------

type decodeTarget struct {
	Limit int    `json:"limit"`
	Name  string `json:"name"`
}

func TestExtensionsDecode(t *testing.T) {
	e := httpproblem.Extensions{
		"count":  json.Number("42"),
		"name":   "acme",
		"limits": map[string]any{"limit": json.Number("100"), "name": "burst"},
		"list":   []any{"a", "b"},
		"null":   nil,
	}

	t.Run("into an int", func(t *testing.T) {
		var got int
		if err := e.Decode("count", &got); err != nil {
			t.Fatalf("Decode(\"count\", &int) = %v, want nil", err)
		}
		if got != 42 {
			t.Errorf("decoded %d, want 42", got)
		}
	})

	t.Run("into a string", func(t *testing.T) {
		var got string
		if err := e.Decode("name", &got); err != nil {
			t.Fatalf("Decode(\"name\", &string) = %v, want nil", err)
		}
		if got != "acme" {
			t.Errorf("decoded %q, want %q", got, "acme")
		}
	})

	t.Run("into a struct", func(t *testing.T) {
		var got decodeTarget
		if err := e.Decode("limits", &got); err != nil {
			t.Fatalf("Decode(\"limits\", &struct) = %v, want nil", err)
		}
		want := decodeTarget{Limit: 100, Name: "burst"}
		if got != want {
			t.Errorf("decoded %#v, want %#v", got, want)
		}
	})

	t.Run("into a slice", func(t *testing.T) {
		var got []string
		if err := e.Decode("list", &got); err != nil {
			t.Fatalf("Decode(\"list\", &[]string) = %v, want nil", err)
		}
		if !reflect.DeepEqual(got, []string{"a", "b"}) {
			t.Errorf("decoded %#v, want [a b]", got)
		}
	})

	t.Run("a null member decodes to the zero value", func(t *testing.T) {
		// A present-but-null member is found, so it is not ErrMemberNotFound;
		// encoding/json leaves the destination alone for a JSON null, and
		// Decode is documented as a re-marshal plus decode, so it must too.
		got := "untouched"
		if err := e.Decode("null", &got); err != nil {
			t.Errorf("Decode(\"null\", &string) = %v, want nil", err)
		}
		if got != "untouched" {
			t.Errorf("Decode of a null member set the destination to %q, want it left alone", got)
		}
	})

	t.Run("absent member", func(t *testing.T) {
		var got int
		err := e.Decode("nope", &got)
		if !errors.Is(err, httpproblem.ErrMemberNotFound) {
			t.Errorf("Decode(\"nope\", &int) = %v, want errors.Is(..., ErrMemberNotFound)", err)
		}
	})

	t.Run("value does not fit the destination", func(t *testing.T) {
		var got int
		err := e.Decode("name", &got)
		if err == nil {
			t.Fatal("Decode(\"name\", &int) = nil, want a *MemberError")
		}
		mes := memberErrors(err)
		if len(mes) == 0 {
			t.Fatalf("Decode = %v (%T), want a *MemberError", err, err)
		}
		if mes[0].Member != "name" {
			t.Errorf("*MemberError.Member = %q, want %q", mes[0].Member, "name")
		}
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			t.Errorf("Decode = %v, want it to wrap the *json.UnmarshalTypeError from encoding/json", err)
		}
	})

	t.Run("invalid destination does not panic", func(t *testing.T) {
		// The contract says dst must be a non-nil pointer. It does not name an
		// error for a caller who ignores that, so the reasonable reading is
		// "report it, do not crash".
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("Decode with a non-pointer destination panicked: %v", r)
			}
		}()
		if err := e.Decode("name", "not a pointer"); err == nil {
			t.Error("Decode(\"name\", \"not a pointer\") = nil, want an error")
		}
		var nilPtr *decodeTarget
		if err := e.Decode("limits", nilPtr); err == nil {
			t.Error("Decode(\"limits\", (*decodeTarget)(nil)) = nil, want an error")
		}
	})
}

// TestExtensionsDecodeFromDecodedDocument is the case that matters in
// practice: the values come from UnmarshalJSON, so they are json.Number,
// map[string]any and []any rather than the caller's own types.
func TestExtensionsDecodeFromDecodedDocument(t *testing.T) {
	p := mustUnmarshal(t, []byte(`{"type":"about:blank","rateLimit":{"limit":100,"name":"burst"},"count":9007199254740993}`))

	var rl decodeTarget
	if err := p.Extensions.Decode("rateLimit", &rl); err != nil {
		t.Fatalf("Decode(\"rateLimit\") = %v, want nil", err)
	}
	if want := (decodeTarget{Limit: 100, Name: "burst"}); rl != want {
		t.Errorf("decoded %#v, want %#v", rl, want)
	}

	// 2^53+1 is not representable as a float64; through json.Number it is.
	var count int64
	if err := p.Extensions.Decode("count", &count); err != nil {
		t.Fatalf("Decode(\"count\") = %v, want nil", err)
	}
	if count != 9007199254740993 {
		t.Errorf("decoded %d, want 9007199254740993 (precision was lost)", count)
	}
}

// ---------------------------------------------------------------------------
// Validate
// ---------------------------------------------------------------------------

func TestExtensionsValidate(t *testing.T) {
	t.Run("well formed", func(t *testing.T) {
		e := httpproblem.Extensions{"balance": 30, "Type": 1, "traceId": "x"}
		if err := e.Validate(); err != nil {
			t.Errorf("Validate() = %v, want nil", err)
		}
	})

	t.Run("collects every name defect", func(t *testing.T) {
		e := httpproblem.Extensions{
			"":       1,
			"type":   2,
			"status": 3,
			"ok":     4,
		}
		err := e.Validate()
		if err == nil {
			t.Fatal("Validate() = nil, want three findings")
		}
		if !errors.Is(err, httpproblem.ErrEmptyMemberName) {
			t.Errorf("Validate() = %v, want errors.Is(..., ErrEmptyMemberName)", err)
		}
		if !errors.Is(err, httpproblem.ErrReservedMember) {
			t.Errorf("Validate() = %v, want errors.Is(..., ErrReservedMember)", err)
		}
		for _, w := range []struct {
			member   string
			sentinel error
		}{
			{"", httpproblem.ErrEmptyMemberName},
			{"type", httpproblem.ErrReservedMember},
			{"status", httpproblem.ErrReservedMember},
		} {
			if !hasMemberError(err, w.member, w.sentinel) {
				t.Errorf("Validate(): missing *MemberError{Member:%q} wrapping %v; got %s",
					w.member, w.sentinel, describeMemberErrors(err))
			}
		}
	})
}

// ---------------------------------------------------------------------------
// MemberError
// ---------------------------------------------------------------------------

func TestMemberErrorFormat(t *testing.T) {
	// The message format is part of the documented contract, unlike the text of
	// the sentinels, which tests must never match on.
	me := &httpproblem.MemberError{Member: "status", Err: errors.New("boom")}

	const want = `httpproblem: member "status": boom`
	if got := me.Error(); got != want {
		t.Errorf("MemberError.Error() = %q, want %q", got, want)
	}

	empty := &httpproblem.MemberError{Member: "", Err: httpproblem.ErrEmptyMemberName}
	if got := empty.Error(); got == "" {
		t.Error("MemberError.Error() with an empty member returned the empty string")
	}
}

func TestMemberErrorUnwrap(t *testing.T) {
	inner := errors.New("inner")
	me := &httpproblem.MemberError{Member: "x", Err: inner}

	if got := me.Unwrap(); got != inner {
		t.Errorf("MemberError.Unwrap() = %v, want the wrapped error", got)
	}
	if !errors.Is(me, inner) {
		t.Error("errors.Is(memberError, inner) = false, want true")
	}

	var target *httpproblem.MemberError
	if !errors.As(error(me), &target) {
		t.Error("errors.As(memberError, &*MemberError) = false, want true")
	}
}

func TestSentinelsAreDistinct(t *testing.T) {
	sentinels := map[string]error{
		"ErrReservedMember":  httpproblem.ErrReservedMember,
		"ErrEmptyMemberName": httpproblem.ErrEmptyMemberName,
		"ErrInvalidStatus":   httpproblem.ErrInvalidStatus,
		"ErrWrongType":       httpproblem.ErrWrongType,
		"ErrNotAnObject":     httpproblem.ErrNotAnObject,
		"ErrMemberNotFound":  httpproblem.ErrMemberNotFound,
		"ErrNilProblem":      httpproblem.ErrNilProblem,
	}

	for nameA, a := range sentinels {
		if a == nil {
			t.Errorf("%s is nil", nameA)
			continue
		}
		for nameB, b := range sentinels {
			if nameA == nameB {
				continue
			}
			if errors.Is(a, b) {
				t.Errorf("errors.Is(%s, %s) = true; the sentinels must be distinguishable", nameA, nameB)
			}
		}
	}
}
