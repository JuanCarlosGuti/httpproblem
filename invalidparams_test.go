package httpproblem_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

var validationParams = []httpproblem.InvalidParam{
	{Name: "age", Reason: "must be a positive integer"},
	{Name: "color", Reason: "must be one of green, red or blue"},
}

func TestValidationProblem(t *testing.T) {
	p := httpproblem.ValidationProblem("the request body failed validation", validationParams...)

	if p.Status != 422 {
		t.Errorf("Status = %d, want 422", p.Status)
	}
	if want := "Unprocessable Entity"; p.Title != want {
		t.Errorf("Title = %q, want %q", p.Title, want)
	}
	if p.Type != "" {
		t.Errorf("Type = %q, want %q so that callers can attach their own", p.Type, "")
	}

	// The document is byte-compared against the shared fixture: the member
	// name, the field names and the ordering are all part of the contract.
	want := string(readFixture(t, "valid_invalid_params.json"))
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("document:\n got %s\nwant %s", got, want)
	}
}

// TestValidationProblemWithoutParamsOmitsTheMember is checklist case I.66.
func TestValidationProblemWithoutParamsOmitsTheMember(t *testing.T) {
	p := httpproblem.ValidationProblem("nothing specific")

	const want = `{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"nothing specific"}`
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("document:\n got %s\nwant %s", got, want)
	}
	if _, present := p.Extensions[httpproblem.InvalidParamsMember]; present {
		t.Errorf("the %q member is present with no params: %#v", httpproblem.InvalidParamsMember, p.Extensions)
	}

	params, err := p.InvalidParams()
	if err != nil {
		t.Errorf("InvalidParams() = _, %v; want nil", err)
	}
	if params != nil {
		t.Errorf("InvalidParams() = %#v, want nil for an absent member", params)
	}
}

// TestWithInvalidParamsReplaces is checklist case I.67: replace, never append.
func TestWithInvalidParamsReplaces(t *testing.T) {
	first := httpproblem.InvalidParam{Name: "a", Reason: "first"}
	second := httpproblem.InvalidParam{Name: "b", Reason: "second"}

	p := httpproblem.UnprocessableEntity("d").
		WithInvalidParams(first).
		WithInvalidParams(second)

	got, err := p.InvalidParams()
	if err != nil {
		t.Fatalf("InvalidParams() = _, %v; want nil", err)
	}
	want := []httpproblem.InvalidParam{second}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("InvalidParams() = %#v, want %#v: WithInvalidParams replaces the member", got, want)
	}
}

func TestWithInvalidParamsWithoutParamsRemovesTheMember(t *testing.T) {
	p := httpproblem.UnprocessableEntity("d").WithInvalidParams(validationParams...)
	cleared := p.WithInvalidParams()

	if _, present := cleared.Extensions[httpproblem.InvalidParamsMember]; present {
		t.Errorf("WithInvalidParams() with no params left the member in place: %#v", cleared.Extensions)
	}
	const want = `{"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"d"}`
	if got := string(mustMarshal(t, cleared)); got != want {
		t.Errorf("document:\n got %s\nwant %s", got, want)
	}

	// The receiver keeps its params.
	if got, _ := p.InvalidParams(); len(got) != 2 {
		t.Errorf("the receiver lost its params: %#v", got)
	}
}

func TestWithInvalidParamsOnAnyProblem(t *testing.T) {
	// The member is not tied to 422: any problem can carry it.
	p := httpproblem.BadRequest("d").
		WithType("https://example.com/probs/validation").
		WithInvalidParams(validationParams[0])

	const want = `{"type":"https://example.com/probs/validation","title":"Bad Request","status":400,` +
		`"detail":"d","invalid-params":[{"name":"age","reason":"must be a positive integer"}]}`
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("document:\n got %s\nwant %s", got, want)
	}
}

// TestInvalidParamsFromDecodedDocument is checklist case I.68, the one an
// implementer forgets: after UnmarshalJSON the member holds []any of
// map[string]any, not []InvalidParam.
func TestInvalidParamsFromDecodedDocument(t *testing.T) {
	p := mustUnmarshal(t, readFixture(t, "valid_invalid_params.json"))

	got, err := p.InvalidParams()
	if err != nil {
		t.Fatalf("InvalidParams() on a decoded document = _, %v; want nil", err)
	}
	if !reflect.DeepEqual(got, validationParams) {
		t.Errorf("InvalidParams() = %#v, want %#v", got, validationParams)
	}
}

// TestInvalidParamsMalformed is checklist case I.69.
func TestInvalidParamsMalformed(t *testing.T) {
	tests := []struct {
		name  string
		value any
	}{
		{"a string", "not a list"},
		{"an array of numbers", []any{json.Number("1"), json.Number("2")}},
		{"an object instead of an array", map[string]any{"name": "age"}},
		{"an array of strings", []any{"age"}},
		{"a number", json.Number("42")},
		{"a bool", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := httpproblem.UnprocessableEntity("d").With(httpproblem.InvalidParamsMember, tc.value)

			got, err := p.InvalidParams()
			if err == nil {
				t.Fatalf("InvalidParams() with %s = %#v, nil; want a *MemberError", tc.name, got)
			}
			if got != nil {
				t.Errorf("InvalidParams() returned %#v alongside the error, want nil", got)
			}

			mes := memberErrors(err)
			if len(mes) == 0 {
				t.Fatalf("InvalidParams() = %v (%T), want a *MemberError", err, err)
			}
			if mes[0].Member != httpproblem.InvalidParamsMember {
				t.Errorf("*MemberError.Member = %q, want %q", mes[0].Member, httpproblem.InvalidParamsMember)
			}
			var typeErr *json.UnmarshalTypeError
			if !errors.As(err, &typeErr) {
				t.Errorf("InvalidParams() = %v, want it to wrap the *json.UnmarshalTypeError from encoding/json", err)
			}
		})
	}
}

func TestInvalidParamsIsAbsentByDefault(t *testing.T) {
	for _, p := range []*httpproblem.Problem{
		{},
		httpproblem.NotFound("d"),
		httpproblem.NotFound("d").With("other", 1),
	} {
		got, err := p.InvalidParams()
		if err != nil {
			t.Errorf("InvalidParams() = _, %v; want nil", err)
		}
		if got != nil {
			t.Errorf("InvalidParams() = %#v, want nil", got)
		}
	}
}

// TestInvalidParamHasNoValueField is a design test, not a decoration: decision
// 6 of DECISIONES.md forbids a field that would carry rejected user input, and
// adding one later would be a silent privacy regression.
func TestInvalidParamHasNoValueField(t *testing.T) {
	typ := reflect.TypeOf(httpproblem.InvalidParam{})

	if typ.NumField() != 2 {
		t.Errorf("InvalidParam has %d fields, want exactly 2 (Name, Reason)", typ.NumField())
	}
	for i := 0; i < typ.NumField(); i++ {
		switch name := typ.Field(i).Name; name {
		case "Name", "Reason":
		default:
			t.Errorf("InvalidParam has an unexpected field %q; DECISIONES.md decision 6 forbids "+
				"carrying the rejected value", name)
		}
	}

	if got := typ.Field(0).Tag.Get("json"); got != "name" {
		t.Errorf("Name json tag = %q, want %q", got, "name")
	}
	if got := typ.Field(1).Tag.Get("json"); got != "reason" {
		t.Errorf("Reason json tag = %q, want %q", got, "reason")
	}
}
