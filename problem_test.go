package httpproblem_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

// Compile-time assertion: only *Problem is an error. If Error/Unwrap ever get
// a value receiver this still compiles, so TestOnlyPointerImplementsError
// below is the part that actually detects the regression.
var _ error = (*httpproblem.Problem)(nil)

// ---------------------------------------------------------------------------
// Zero value
// ---------------------------------------------------------------------------

func TestZeroValueIsUsable(t *testing.T) {
	const wantJSON = `{"type":"about:blank"}`

	if got := (&httpproblem.Problem{}).Error(); got != httpproblem.TypeAboutBlank {
		t.Errorf("(&Problem{}).Error() = %q, want %q", got, httpproblem.TypeAboutBlank)
	}

	// Both the value and the pointer must produce the same document. If
	// MarshalJSON had a pointer receiver the value case would fall back to the
	// reflection encoder and emit PascalCase field names.
	if got := string(mustMarshal(t, httpproblem.Problem{})); got != wantJSON {
		t.Errorf("json.Marshal(Problem{}) = %s, want %s", got, wantJSON)
	}
	if got := string(mustMarshal(t, &httpproblem.Problem{})); got != wantJSON {
		t.Errorf("json.Marshal(&Problem{}) = %s, want %s", got, wantJSON)
	}

	if got := (&httpproblem.Problem{}).StatusCode(); got != http.StatusInternalServerError {
		t.Errorf("(&Problem{}).StatusCode() = %d, want %d", got, http.StatusInternalServerError)
	}
	if err := (&httpproblem.Problem{}).Unwrap(); err != nil {
		t.Errorf("(&Problem{}).Unwrap() = %v, want nil", err)
	}
	if err := (&httpproblem.Problem{}).Validate(); err != nil {
		t.Errorf("(&Problem{}).Validate() = %v, want nil", err)
	}
	if got := (&httpproblem.Problem{}).TraceID(); got != "" {
		t.Errorf("(&Problem{}).TraceID() = %q, want %q", got, "")
	}
}

// TestMarshalJSONValueReceiverTrap is the only defence against MarshalJSON
// being given a pointer receiver. Inside a slice, a map or a struct field the
// Problem values are not addressable, so a pointer-receiver marshaller would
// silently not be used and encoding/json would emit
// {"Type":...,"Extensions":{...}} instead. See DECISIONES.md, decision 3.
func TestMarshalJSONValueReceiverTrap(t *testing.T) {
	p := httpproblem.Problem{
		Title:  "Not Found",
		Status: http.StatusNotFound,
	}
	const wantOne = `{"type":"about:blank","title":"Not Found","status":404}`

	t.Run("slice of values", func(t *testing.T) {
		got := string(mustMarshal(t, []httpproblem.Problem{p}))
		want := "[" + wantOne + "]"
		if got != want {
			t.Errorf("json.Marshal([]Problem{p}) = %s, want %s", got, want)
		}
	})

	t.Run("struct field", func(t *testing.T) {
		got := string(mustMarshal(t, struct {
			P httpproblem.Problem `json:"p"`
		}{p}))
		want := `{"p":` + wantOne + `}`
		if got != want {
			t.Errorf("json.Marshal(struct{P Problem}) = %s, want %s", got, want)
		}
	})

	t.Run("map value", func(t *testing.T) {
		got := string(mustMarshal(t, map[string]httpproblem.Problem{"p": p}))
		want := `{"p":` + wantOne + `}`
		if got != want {
			t.Errorf("json.Marshal(map[string]Problem) = %s, want %s", got, want)
		}
	})
}

// TestReceiverSets pins the whole receiver table of DECISIONES.md, decision 3.
// It is written with reflection rather than with a failing errors.As call
// because go vet rejects the latter at build time, and go vet is part of the
// CI gate.
func TestReceiverSets(t *testing.T) {
	var (
		value       = reflect.TypeOf(httpproblem.Problem{})
		pointer     = reflect.TypeOf(&httpproblem.Problem{})
		errorIface  = reflect.TypeOf((*error)(nil)).Elem()
		marshaler   = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
		unmarshaler = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	)

	if value.Implements(errorIface) {
		t.Error("Problem (the value type) implements error; Error and Unwrap must have pointer " +
			"receivers so that errors.As(err, &p) with var p *Problem is the one and only form")
	}
	if !pointer.Implements(errorIface) {
		t.Error("*Problem does not implement error")
	}
	if !value.Implements(marshaler) {
		t.Error("Problem (the value type) does not implement json.Marshaler; with a pointer " +
			"receiver, a Problem inside a slice or a struct field would be encoded by reflection")
	}
	if value.Implements(unmarshaler) {
		t.Error("Problem (the value type) implements json.Unmarshaler; UnmarshalJSON must have a " +
			"pointer receiver")
	}
	if !pointer.Implements(unmarshaler) {
		t.Error("*Problem does not implement json.Unmarshaler")
	}
}

// TestErrorsAsFindsTheProblem is the runtime half of the receiver contract.
func TestErrorsAsFindsTheProblem(t *testing.T) {
	want := httpproblem.Gone("gone for good")
	err := fmt.Errorf("handling request: %w", error(want))

	var got *httpproblem.Problem
	if !errors.As(err, &got) {
		t.Fatal("errors.As(err, &p) with var p *Problem = false, want true")
	}
	if got != want {
		t.Errorf("errors.As returned %#v, want the original problem", got)
	}
}

// ---------------------------------------------------------------------------
// Error()
// ---------------------------------------------------------------------------

func TestErrorFormat(t *testing.T) {
	tests := []struct {
		name string
		p    *httpproblem.Problem
		want string
	}{
		{"zero value", &httpproblem.Problem{}, "about:blank"},
		{"status and title only", httpproblem.New(http.StatusNotFound, ""), "404 Not Found"},
		{"with detail", httpproblem.New(http.StatusNotFound, "sin usuario 42"), "404 Not Found: sin usuario 42"},
		{
			"with detail and cause",
			httpproblem.New(http.StatusNotFound, "sin usuario 42").WithCause(sql.ErrNoRows),
			"404 Not Found: sin usuario 42: sql: no rows in result set",
		},
		{"no status, no title", httpproblem.New(0, "boom"), "about:blank: boom"},
		// http.StatusText(599) is "", so New(599, ...) leaves Title empty and
		// the head is just the status code.
		{"unknown status code", httpproblem.New(599, "raro"), "599: raro"},
		{"own type, no status", (&httpproblem.Problem{Type: "urn:x"}).WithDetail("d"), "urn:x: d"},

		// Rows below are not in the README table; they are the natural reading
		// of the documented algorithm and pin the remaining branches.
		{"title without status", &httpproblem.Problem{Title: "Only title"}, "Only title"},
		{"status without title", &httpproblem.Problem{Status: 404, Type: "urn:x"}, "404"},
		{"type used as head with cause", (&httpproblem.Problem{Type: "urn:x"}).WithCause(errors.New("boom")), "urn:x: boom"},
		{"cause without detail", httpproblem.New(http.StatusNotFound, "").WithCause(errors.New("boom")), "404 Not Found: boom"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.p.Error(); got != tc.want {
				t.Errorf("Error() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestErrorNeverReturnsEmptyString(t *testing.T) {
	for _, p := range []*httpproblem.Problem{
		{},
		{Type: ""},
		{Status: 0, Title: "", Type: "", Detail: ""},
	} {
		if got := p.Error(); got == "" {
			t.Errorf("Error() on %#v returned the empty string; it must fall back to %q",
				p, httpproblem.TypeAboutBlank)
		}
	}
}

// ---------------------------------------------------------------------------
// Cause chain
// ---------------------------------------------------------------------------

type domainError struct{ Code string }

func (e *domainError) Error() string { return "domain error " + e.Code }

func TestErrorsIsThroughCause(t *testing.T) {
	p := httpproblem.NotFound("no user").WithCause(sql.ErrNoRows)

	if !errors.Is(p, sql.ErrNoRows) {
		t.Errorf("errors.Is(problem, sql.ErrNoRows) = false, want true; Unwrap() = %v", p.Unwrap())
	}
	if errors.Is(p, sql.ErrConnDone) {
		t.Error("errors.Is(problem, sql.ErrConnDone) = true, want false")
	}
	if got := p.Unwrap(); !errors.Is(got, sql.ErrNoRows) {
		t.Errorf("Unwrap() = %v, want sql.ErrNoRows", got)
	}
}

func TestErrorsAsThroughCause(t *testing.T) {
	want := &domainError{Code: "E42"}
	// Two levels of wrapping between the problem and the domain error.
	p := httpproblem.Conflict("conflict").WithCause(fmt.Errorf("saving: %w", want))

	var got *domainError
	if !errors.As(p, &got) {
		t.Fatalf("errors.As(problem, &*domainError) = false, want true; Error() = %q", p.Error())
	}
	if got != want {
		t.Errorf("errors.As returned %#v, want the original %#v", got, want)
	}
}

func TestWithCauseNilClearsPreviousCause(t *testing.T) {
	withCause := httpproblem.NotFound("no user").WithCause(sql.ErrNoRows)
	cleared := withCause.WithCause(nil)

	if got := cleared.Unwrap(); got != nil {
		t.Errorf("WithCause(nil).Unwrap() = %v, want nil", got)
	}
	if errors.Is(cleared, sql.ErrNoRows) {
		t.Error("errors.Is(cleared, sql.ErrNoRows) = true, want false: WithCause(nil) must clear the cause")
	}
	if got, want := cleared.Error(), "404 Not Found: no user"; got != want {
		t.Errorf("Error() after WithCause(nil) = %q, want %q", got, want)
	}
	// The original must be untouched.
	if got := withCause.Unwrap(); got == nil {
		t.Error("WithCause(nil) mutated the receiver: the original lost its cause")
	}
}

// TestCauseIsNeverSerialised is the information-leak test: whatever the cause
// says must never reach the wire.
func TestCauseIsNeverSerialised(t *testing.T) {
	const secret = "pq: password authentication failed for user \"admin\""
	p := httpproblem.InternalServerError("something went wrong").
		WithCause(errors.New(secret))

	body := string(mustMarshal(t, p))
	if strings.Contains(body, "password authentication") {
		t.Errorf("the cause leaked into the document: %s", body)
	}
	const want = `{"type":"about:blank","title":"Internal Server Error","status":500,"detail":"something went wrong"}`
	if body != want {
		t.Errorf("json.Marshal(p) = %s, want %s", body, want)
	}
}

// ---------------------------------------------------------------------------
// Builders return copies
// ---------------------------------------------------------------------------

func TestBuildersNeverMutateTheReceiver(t *testing.T) {
	base := httpproblem.NotFound("a").With("k", "v")
	before := string(mustMarshal(t, base))

	builders := []struct {
		name  string
		apply func(*httpproblem.Problem) *httpproblem.Problem
	}{
		{"WithType", func(p *httpproblem.Problem) *httpproblem.Problem { return p.WithType("urn:other") }},
		{"WithTitle", func(p *httpproblem.Problem) *httpproblem.Problem { return p.WithTitle("other") }},
		{"WithStatus", func(p *httpproblem.Problem) *httpproblem.Problem { return p.WithStatus(500) }},
		{"WithDetail", func(p *httpproblem.Problem) *httpproblem.Problem { return p.WithDetail("b") }},
		{"WithInstance", func(p *httpproblem.Problem) *httpproblem.Problem { return p.WithInstance("/i") }},
		{"WithCause", func(p *httpproblem.Problem) *httpproblem.Problem { return p.WithCause(errors.New("boom")) }},
		{"With", func(p *httpproblem.Problem) *httpproblem.Problem { return p.With("k2", "v2") }},
		{"With overwriting", func(p *httpproblem.Problem) *httpproblem.Problem { return p.With("k", "OTHER") }},
		{"Without", func(p *httpproblem.Problem) *httpproblem.Problem { return p.Without("k") }},
		{"WithExtensions", func(p *httpproblem.Problem) *httpproblem.Problem {
			return p.WithExtensions(map[string]int{"n": 1})
		}},
		{"WithTraceID", func(p *httpproblem.Problem) *httpproblem.Problem { return p.WithTraceID("t-1") }},
		{"WithInvalidParams", func(p *httpproblem.Problem) *httpproblem.Problem {
			return p.WithInvalidParams(httpproblem.InvalidParam{Name: "n", Reason: "r"})
		}},
		{"Clone", func(p *httpproblem.Problem) *httpproblem.Problem { return p.Clone() }},
		{"Normalize", func(p *httpproblem.Problem) *httpproblem.Problem { return p.Normalize() }},
	}

	for _, b := range builders {
		t.Run(b.name, func(t *testing.T) {
			derived := b.apply(base)
			if derived == base {
				t.Fatalf("%s returned the receiver itself; builders must return a copy", b.name)
			}
			if got := string(mustMarshal(t, base)); got != before {
				t.Errorf("%s mutated the receiver: it now marshals to %s, want %s", b.name, got, before)
			}
			if base.Detail != "a" {
				t.Errorf("%s mutated the receiver Detail: got %q, want %q", b.name, base.Detail, "a")
			}
			if len(base.Extensions) != 1 {
				t.Errorf("%s changed the receiver Extensions: got %d members, want 1", b.name, len(base.Extensions))
			}
		})
	}
}

// TestChainedBuildersLeaveTheOriginalAlone is case B.6 of the checklist: the
// derived problem must not share the Extensions map with its parent.
func TestChainedBuildersLeaveTheOriginalAlone(t *testing.T) {
	p1 := httpproblem.NotFound("a").With("k", "v")
	p2 := p1.WithDetail("b").With("k2", "v2").Without("k")

	if p1.Detail != "a" {
		t.Errorf("p1.Detail = %q, want %q", p1.Detail, "a")
	}
	if p2.Detail != "b" {
		t.Errorf("p2.Detail = %q, want %q", p2.Detail, "b")
	}
	if got := p1.Extensions.Names(); !reflect.DeepEqual(got, []string{"k"}) {
		t.Errorf("p1.Extensions.Names() = %v, want [k]: the derived problem shares the map", got)
	}
	if got := p2.Extensions.Names(); !reflect.DeepEqual(got, []string{"k2"}) {
		t.Errorf("p2.Extensions.Names() = %v, want [k2]", got)
	}
}

// TestCloneIsShallowInValues pins documented behaviour, it does not lament it:
// Clone copies the map but shares the values it holds.
func TestCloneIsShallowInValues(t *testing.T) {
	list := []string{"a"}
	p1 := (&httpproblem.Problem{}).With("list", list)
	p2 := p1.Clone()

	shared, ok := p1.Extensions["list"].([]string)
	if !ok {
		t.Fatalf("p1.Extensions[\"list\"] has type %T, want []string", p1.Extensions["list"])
	}
	shared[0] = "MUTATED"

	got := string(mustMarshal(t, p2))
	if !strings.Contains(got, "MUTATED") {
		t.Errorf("Clone() deep-copied the extension values; got %s, want the mutation to be visible "+
			"(documented behaviour: the map is copied, the values are shared)", got)
	}

	// The map itself, however, must be independent.
	clone := p1.Clone()
	if clone.Extensions == nil {
		t.Fatal("Clone() dropped the Extensions map")
	}
	clone.Extensions["other"] = 1
	if _, exists := p1.Extensions["other"]; exists {
		t.Error("Clone() shared the map itself: adding a member to the clone changed the original")
	}
}

// TestSharedTemplateIsSafeUnderConcurrency covers checklist case B.7. Run it
// with -race.
func TestSharedTemplateIsSafeUnderConcurrency(t *testing.T) {
	template := httpproblem.Forbidden("insufficient credit").
		WithType("https://example.com/probs/out-of-credit").
		With("balance", 30)
	want := string(mustMarshal(t, template))

	const goroutines = 100
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(i int) {
			defer wg.Done()
			derived := template.
				WithDetail(fmt.Sprintf("request %d", i)).
				With("attempt", i).
				WithCause(fmt.Errorf("attempt %d failed", i))
			if derived.Detail == template.Detail {
				t.Errorf("derived problem %d shares Detail with the template", i)
			}
		}(i)
	}
	wg.Wait()

	if got := string(mustMarshal(t, template)); got != want {
		t.Errorf("the shared template changed under concurrent derivation:\n got %s\nwant %s", got, want)
	}
	if template.Unwrap() != nil {
		t.Error("the shared template picked up a cause from a derived problem")
	}
}

// ---------------------------------------------------------------------------
// StatusCode / Normalize
// ---------------------------------------------------------------------------

func TestStatusCode(t *testing.T) {
	tests := []struct {
		status int
		want   int
	}{
		{0, 500},
		{-5, 500},
		{-1, 500},
		{99, 500},
		{100, 100},
		{200, 200},
		{404, 404},
		{500, 500},
		{599, 599},
		{600, 500},
		{9999, 500},
	}

	for _, tc := range tests {
		p := &httpproblem.Problem{Status: tc.status}
		if got := p.StatusCode(); got != tc.want {
			t.Errorf("Problem{Status:%d}.StatusCode() = %d, want %d", tc.status, got, tc.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name       string
		in         *httpproblem.Problem
		wantStatus int
		wantTitle  string
		wantType   string
	}{
		{"unset status", &httpproblem.Problem{}, 500, "Internal Server Error", ""},
		{"negative status", &httpproblem.Problem{Status: -5}, 500, "Internal Server Error", ""},
		{"below range", &httpproblem.Problem{Status: 99}, 500, "Internal Server Error", ""},
		{"above range", &httpproblem.Problem{Status: 600}, 500, "Internal Server Error", ""},
		{"known status", &httpproblem.Problem{Status: 404}, 404, "Not Found", ""},
		{"explicit about:blank", &httpproblem.Problem{Type: "about:blank", Status: 404}, 404, "Not Found", "about:blank"},
		// http.StatusText(599) is "": Normalize must not invent a title.
		{"unknown status keeps an empty title", &httpproblem.Problem{Status: 599}, 599, "", ""},
		{"own title is kept", &httpproblem.Problem{Status: 404, Title: "Mine"}, 404, "Mine", ""},
		// With a type of its own the title belongs to the author.
		{"own type keeps an empty title", &httpproblem.Problem{Type: "urn:x", Status: 404}, 404, "", "urn:x"},
		{"own type and title", &httpproblem.Problem{Type: "urn:x", Status: 404, Title: "Mine"}, 404, "Mine", "urn:x"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.in.Normalize()
			if got.Status != tc.wantStatus {
				t.Errorf("Normalize().Status = %d, want %d", got.Status, tc.wantStatus)
			}
			if got.Title != tc.wantTitle {
				t.Errorf("Normalize().Title = %q, want %q", got.Title, tc.wantTitle)
			}
			if got.Type != tc.wantType {
				t.Errorf("Normalize().Type = %q, want %q (Normalize must not rewrite Type)", got.Type, tc.wantType)
			}
		})
	}
}

func TestNormalizeChangesNothingElse(t *testing.T) {
	cause := errors.New("boom")
	p := httpproblem.New(404, "detail").
		WithInstance("/requests/1").
		With("k", "v").
		WithCause(cause)

	got := p.Normalize()

	if got.Detail != "detail" {
		t.Errorf("Normalize().Detail = %q, want %q", got.Detail, "detail")
	}
	if got.Instance != "/requests/1" {
		t.Errorf("Normalize().Instance = %q, want %q", got.Instance, "/requests/1")
	}
	if v, ok := got.Extensions["k"]; !ok || v != "v" {
		t.Errorf("Normalize() lost the extension members: got %v", got.Extensions)
	}
	// A normalised copy is still the same error, so a handler can normalise and
	// still log the cause.
	if !errors.Is(got, cause) {
		t.Errorf("Normalize() dropped the cause: Unwrap() = %v, want %v", got.Unwrap(), cause)
	}
	if p.Status != 404 {
		t.Errorf("Normalize() mutated the receiver: Status = %d, want 404", p.Status)
	}
}

// ---------------------------------------------------------------------------
// Validate
// ---------------------------------------------------------------------------

func TestValidateAcceptsWellFormedProblems(t *testing.T) {
	tests := []struct {
		name string
		p    *httpproblem.Problem
	}{
		{"zero value", &httpproblem.Problem{}},
		{"status unset", httpproblem.New(0, "d")},
		{"lower bound", &httpproblem.Problem{Status: 100}},
		{"upper bound", &httpproblem.Problem{Status: 599}},
		{"ordinary problem", httpproblem.NotFound("d").With("k", "v")},
		// Reserved names are case-sensitive, so these are legal extensions.
		{"capitalised names are not reserved", (&httpproblem.Problem{}).With("Type", 1).With("TYPE", 2)},
		{"trace id extension", httpproblem.NotFound("d").WithTraceID("t-1")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.p.Validate(); err != nil {
				t.Errorf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestValidateRejectsBadStatus(t *testing.T) {
	for _, status := range []int{-5, 1, 99, 600, 9999} {
		p := &httpproblem.Problem{Status: status}
		err := p.Validate()
		if err == nil {
			t.Errorf("Validate() on Status=%d = nil, want an error wrapping ErrInvalidStatus", status)
			continue
		}
		if !errors.Is(err, httpproblem.ErrInvalidStatus) {
			t.Errorf("Validate() on Status=%d = %v, want errors.Is(..., ErrInvalidStatus)", status, err)
		}
		if !hasMemberError(err, httpproblem.MemberStatus, httpproblem.ErrInvalidStatus) {
			t.Errorf("Validate() on Status=%d: want a *MemberError with Member=%q; got %s",
				status, httpproblem.MemberStatus, describeMemberErrors(err))
		}
	}
}

func TestValidateRejectsBadExtensionNames(t *testing.T) {
	tests := []struct {
		name     string
		member   string
		sentinel error
	}{
		{"empty name", "", httpproblem.ErrEmptyMemberName},
		{"reserved type", httpproblem.MemberType, httpproblem.ErrReservedMember},
		{"reserved title", httpproblem.MemberTitle, httpproblem.ErrReservedMember},
		{"reserved status", httpproblem.MemberStatus, httpproblem.ErrReservedMember},
		{"reserved detail", httpproblem.MemberDetail, httpproblem.ErrReservedMember},
		{"reserved instance", httpproblem.MemberInstance, httpproblem.ErrReservedMember},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := httpproblem.NotFound("d").With(tc.member, "x")
			err := p.Validate()
			if err == nil {
				t.Fatalf("Validate() with extension %q = nil, want an error", tc.member)
			}
			if !errors.Is(err, tc.sentinel) {
				t.Errorf("Validate() with extension %q = %v, want errors.Is(..., %v)", tc.member, err, tc.sentinel)
			}
			if !hasMemberError(err, tc.member, tc.sentinel) {
				t.Errorf("Validate() with extension %q: want a *MemberError with Member=%q wrapping %v; got %s",
					tc.member, tc.member, tc.sentinel, describeMemberErrors(err))
			}
		})
	}
}

// TestValidateJoinsEveryFinding is checklist case I.63: Validate must not stop
// at the first defect.
func TestValidateJoinsEveryFinding(t *testing.T) {
	p := (&httpproblem.Problem{Status: 99}).
		With("", "empty name").
		With(httpproblem.MemberType, "reserved")

	err := p.Validate()
	if err == nil {
		t.Fatal("Validate() = nil, want three joined findings")
	}

	for _, want := range []error{
		httpproblem.ErrInvalidStatus,
		httpproblem.ErrEmptyMemberName,
		httpproblem.ErrReservedMember,
	} {
		if !errors.Is(err, want) {
			t.Errorf("Validate() = %v, want errors.Is(..., %v): all findings must be joined", err, want)
		}
	}

	wants := []struct {
		member   string
		sentinel error
	}{
		{httpproblem.MemberStatus, httpproblem.ErrInvalidStatus},
		{"", httpproblem.ErrEmptyMemberName},
		{httpproblem.MemberType, httpproblem.ErrReservedMember},
	}
	for _, w := range wants {
		if !hasMemberError(err, w.member, w.sentinel) {
			t.Errorf("Validate(): missing *MemberError{Member:%q} wrapping %v; got %s",
				w.member, w.sentinel, describeMemberErrors(err))
		}
	}
}

// ---------------------------------------------------------------------------
// WithExtensions
// ---------------------------------------------------------------------------

type extensionStruct struct {
	Balance  int      `json:"balance"`
	Accounts []string `json:"accounts"`
}

type unmarshalableField struct {
	OK  string   `json:"ok"`
	Bad chan int `json:"bad"`
}

func TestWithExtensionsFlattensObjects(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want string
	}{
		{
			"struct",
			extensionStruct{Balance: 30, Accounts: []string{"/a/1"}},
			`{"type":"about:blank","accounts":["/a/1"],"balance":30}`,
		},
		{
			"pointer to struct",
			&extensionStruct{Balance: 30, Accounts: []string{"/a/1"}},
			`{"type":"about:blank","accounts":["/a/1"],"balance":30}`,
		},
		{
			"map",
			map[string]int{"b": 2, "a": 1},
			`{"type":"about:blank","a":1,"b":2}`,
		},
		{
			"pointer to map",
			&map[string]int{"a": 1},
			`{"type":"about:blank","a":1}`,
		},
		{
			// A nil value is a documented no-op, not an error.
			"nil",
			nil,
			`{"type":"about:blank"}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := (&httpproblem.Problem{}).WithExtensions(tc.v)
			if err := p.Validate(); err != nil {
				t.Fatalf("Validate() after WithExtensions(%T) = %v, want nil", tc.v, err)
			}
			got, err := json.Marshal(p)
			if err != nil {
				t.Fatalf("json.Marshal after WithExtensions(%T) = %v, want nil", tc.v, err)
			}
			if string(got) != tc.want {
				t.Errorf("WithExtensions(%T) produced %s, want %s", tc.v, got, tc.want)
			}
		})
	}
}

func TestWithExtensionsReplacesExistingMembers(t *testing.T) {
	p := (&httpproblem.Problem{}).
		With("balance", 1).
		With("keep", "me").
		WithExtensions(extensionStruct{Balance: 30, Accounts: []string{"/a/1"}})

	want := `{"type":"about:blank","accounts":["/a/1"],"balance":30,"keep":"me"}`
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("WithExtensions did not replace the colliding member:\n got %s\nwant %s", got, want)
	}
}

// TestWithExtensionsDefersErrors covers checklist case I.70: a value that is
// not a JSON object records an error that surfaces later, in both Validate and
// MarshalJSON, as a *MemberError with an empty Member.
func TestWithExtensionsDefersErrors(t *testing.T) {
	tests := []struct {
		name string
		v    any
	}{
		{"slice", []int{1, 2}},
		{"string", "not an object"},
		{"int", 42},
		{"bool", true},
		{"float", 1.5},
		{"unmarshalable struct field", unmarshalableField{OK: "yes"}},
		{"unmarshalable value", make(chan int)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := (&httpproblem.Problem{}).WithExtensions(tc.v)

			verr := p.Validate()
			if verr == nil {
				t.Fatalf("Validate() after WithExtensions(%T) = nil, want the deferred error", tc.v)
			}
			if len(memberErrors(verr)) == 0 {
				t.Errorf("Validate() after WithExtensions(%T) = %v, want the deferred error wrapped in a *MemberError",
					tc.v, verr)
			}
			for _, me := range memberErrors(verr) {
				if me.Member != "" {
					t.Errorf("Validate(): deferred error has Member=%q, want %q", me.Member, "")
				}
			}

			b, merr := json.Marshal(p)
			if merr == nil {
				t.Errorf("json.Marshal after WithExtensions(%T) = %s, nil; want the deferred error", tc.v, b)
			}
			for _, me := range memberErrors(merr) {
				if me.Member != "" {
					t.Errorf("MarshalJSON: deferred error has Member=%q, want %q", me.Member, "")
				}
			}
		})
	}
}

// TestWithExtensionsReservedNameFailsAtMarshalTime is checklist case I.72:
// WithExtensions does not reject a field tagged with a reserved name; the
// document-level rule fires later.
func TestWithExtensionsReservedNameFailsAtMarshalTime(t *testing.T) {
	type tagged struct {
		Status int `json:"status"`
	}

	p := httpproblem.NotFound("d").WithExtensions(tagged{Status: 7})

	if _, err := json.Marshal(p); err == nil {
		t.Fatal("json.Marshal = nil error, want ErrReservedMember for the flattened \"status\" member")
	} else {
		if !errors.Is(err, httpproblem.ErrReservedMember) {
			t.Errorf("json.Marshal = %v, want errors.Is(..., ErrReservedMember)", err)
		}
		if !hasMemberError(err, httpproblem.MemberStatus, httpproblem.ErrReservedMember) {
			t.Errorf("json.Marshal: want *MemberError{Member:\"status\"}; got %s", describeMemberErrors(err))
		}
	}

	// Validate sees the same defect: it is a reserved extension name.
	if err := p.Validate(); !errors.Is(err, httpproblem.ErrReservedMember) {
		t.Errorf("Validate() = %v, want errors.Is(..., ErrReservedMember)", err)
	}
}

// ---------------------------------------------------------------------------
// With / Without
// ---------------------------------------------------------------------------

func TestWithoutRemovesMembers(t *testing.T) {
	p := httpproblem.NotFound("d").With("a", 1).With("b", 2).With("c", 3)

	got := p.Without("b", "does-not-exist")
	if names := got.Extensions.Names(); !reflect.DeepEqual(names, []string{"a", "c"}) {
		t.Errorf("Without(\"b\", \"does-not-exist\").Extensions.Names() = %v, want [a c]", names)
	}

	// Removing everything must not turn Extensions into a surprise: an empty
	// map and nil both serialise the same, so only the document is asserted.
	empty := p.Without("a", "b", "c")
	if body := string(mustMarshal(t, empty)); body != `{"type":"about:blank","title":"Not Found","status":404,"detail":"d"}` {
		t.Errorf("Without(all) produced %s, want no extension members", body)
	}

	// Without on a problem with no extensions at all must not panic.
	if got := (&httpproblem.Problem{}).Without("x"); got == nil {
		t.Error("Without on a problem with no extensions returned nil")
	}
}

func TestWithNilValueStoresJSONNull(t *testing.T) {
	p := (&httpproblem.Problem{}).With("x", nil)

	want := `{"type":"about:blank","x":null}`
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("With(\"x\", nil) produced %s, want %s", got, want)
	}
	if len(p.Extensions) != 1 {
		t.Errorf("With(\"x\", nil): len(Extensions) = %d, want 1", len(p.Extensions))
	}
}
