package httpproblem_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/juancgutierrezh/httpproblem"
)

// Domain errors and types used by the examples. They are separate from the
// ones in registry_test.go so that each example reads on its own.
var errExampleUserNotFound = errors.New("user not found")

type exampleQuotaError struct{ Limit int }

func (e *exampleQuotaError) Error() string { return "quota exceeded" }

type exampleCredit struct {
	Balance  int      `json:"balance"`
	Accounts []string `json:"accounts"`
}

// Example shows the happy path end to end: build a problem, write it, and get
// a conforming response.
func Example() {
	p := httpproblem.NotFound("no user with id 42").WithInstance("/requests/9f2c")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	if err := httpproblem.Write(rec, req, p); err != nil {
		fmt.Println("write:", err)
		return
	}

	fmt.Println(rec.Code)
	fmt.Println(rec.Header().Get("Content-Type"))
	fmt.Print(rec.Body.String())
	// Output:
	// 404
	// application/problem+json
	// {"type":"about:blank","title":"Not Found","status":404,"detail":"no user with id 42","instance":"/requests/9f2c"}
}

// ExampleNew shows the constructor and the log-oriented Error method.
func ExampleNew() {
	p := httpproblem.New(http.StatusNotFound, "no user with id 42")

	fmt.Printf("type=%q status=%d title=%q\n", p.Type, p.Status, p.Title)
	fmt.Println(p)
	// Output:
	// type="" status=404 title="Not Found"
	// 404 Not Found: no user with id 42
}

// ExampleProblem_With adds a single extension member at the document root.
func ExampleProblem_With() {
	p := httpproblem.TooManyRequests("the period quota is exhausted").With("limit", 100)

	b, err := json.Marshal(p)
	if err != nil {
		fmt.Println("marshal:", err)
		return
	}
	fmt.Println(string(b))
	// Output:
	// {"type":"about:blank","title":"Too Many Requests","status":429,"detail":"the period quota is exhausted","limit":100}
}

// ExampleProblem_WithExtensions flattens a struct into the document root, which
// is where RFC 9457 says extension members belong.
func ExampleProblem_WithExtensions() {
	p := httpproblem.Forbidden("Your current balance is 30, but that costs 50.").
		WithType("https://example.com/probs/out-of-credit").
		WithTitle("You do not have enough credit.").
		WithExtensions(exampleCredit{Balance: 30, Accounts: []string{"/account/12345"}})

	b, err := json.Marshal(p)
	if err != nil {
		fmt.Println("marshal:", err)
		return
	}
	fmt.Println(string(b))
	// Output:
	// {"type":"https://example.com/probs/out-of-credit","title":"You do not have enough credit.","status":403,"detail":"Your current balance is 30, but that costs 50.","accounts":["/account/12345"],"balance":30}
}

// ExampleProblem_UnmarshalJSON decodes a document, including the one
// normalisation applied on the way in: an absent "type" becomes about:blank.
func ExampleProblem_UnmarshalJSON() {
	var p httpproblem.Problem
	if err := json.Unmarshal([]byte(`{"status":404,"title":"Not Found","tenant":"acme"}`), &p); err != nil {
		fmt.Println("decode:", err)
		return
	}

	fmt.Printf("type=%q status=%d\n", p.Type, p.Status)
	fmt.Printf("tenant=%v\n", p.Extensions["tenant"])
	// Output:
	// type="about:blank" status=404
	// tenant=acme
}

// ExampleWrite shows the headers and the exact body Write produces. The body is
// printed with %q so the single trailing newline is visible.
func ExampleWrite() {
	rec := httptest.NewRecorder()

	p := httpproblem.ValidationProblem("the request body failed validation",
		httpproblem.InvalidParam{Name: "age", Reason: "must be a positive integer"},
	)
	if err := httpproblem.Write(rec, nil, p); err != nil {
		fmt.Println("write:", err)
		return
	}

	fmt.Println(rec.Code)
	fmt.Println(rec.Header().Get("X-Content-Type-Options"))
	fmt.Printf("%q\n", rec.Body.String())
	// Output:
	// 422
	// nosniff
	// "{\"type\":\"about:blank\",\"title\":\"Unprocessable Entity\",\"status\":422,\"detail\":\"the request body failed validation\",\"invalid-params\":[{\"name\":\"age\",\"reason\":\"must be a positive integer\"}]}\n"
}

// ExampleRegistry_WriteError maps a wrapped domain error to a problem without
// the handler knowing anything about the domain.
func ExampleRegistry_WriteError() {
	reg := httpproblem.NewRegistry()
	reg.RegisterIs(errExampleUserNotFound, func(error) *httpproblem.Problem {
		return httpproblem.NotFound("no user with that id")
	})

	err := fmt.Errorf("loading user 42: %w", errExampleUserNotFound)

	rec := httptest.NewRecorder()
	if werr := reg.WriteError(rec, nil, err); werr != nil {
		fmt.Println("write:", werr)
		return
	}

	fmt.Println(rec.Code)
	fmt.Print(rec.Body.String())
	// The original error stays reachable on the server side.
	fmt.Println(errors.Is(reg.Problem(err), errExampleUserNotFound))
	// Output:
	// 404
	// {"type":"about:blank","title":"Not Found","status":404,"detail":"no user with that id"}
	// true
}

// ExampleRegisterAs maps by concrete type. The converter receives the unwrapped
// error, so it can read its fields directly.
func ExampleRegisterAs() {
	reg := httpproblem.NewRegistry()
	httpproblem.RegisterAs(reg, func(err *exampleQuotaError) *httpproblem.Problem {
		return httpproblem.TooManyRequests("the period quota is exhausted").With("limit", err.Limit)
	})

	p := reg.Problem(fmt.Errorf("charging account: %w", &exampleQuotaError{Limit: 100}))

	b, err := json.Marshal(p)
	if err != nil {
		fmt.Println("marshal:", err)
		return
	}
	fmt.Println(string(b))
	// Output:
	// {"type":"about:blank","title":"Too Many Requests","status":429,"detail":"the period quota is exhausted","limit":100}
}

// ExampleDescriptor declares a reusable problem type and recognises its
// occurrences later, even through a wrapper.
func ExampleDescriptor() {
	outOfCredit := httpproblem.Descriptor{
		Type:   "https://example.com/probs/out-of-credit",
		Title:  "You do not have enough credit",
		Status: http.StatusForbidden,
	}

	p := outOfCredit.New("Your current balance is 30, but that costs 50.")
	wrapped := fmt.Errorf("charging account 12345: %w", p)

	fmt.Println(p.Status, p.Type)
	fmt.Println(outOfCredit.Matches(wrapped))
	// Output:
	// 403 https://example.com/probs/out-of-credit
	// true
}

// ExampleValidationProblem reports several invalid fields at once.
func ExampleValidationProblem() {
	p := httpproblem.ValidationProblem("the request body failed validation",
		httpproblem.InvalidParam{Name: "age", Reason: "must be a positive integer"},
		httpproblem.InvalidParam{Name: "color", Reason: "must be one of green, red or blue"},
	)

	b, err := json.Marshal(p)
	if err != nil {
		fmt.Println("marshal:", err)
		return
	}
	fmt.Println(string(b))
	// Output:
	// {"type":"about:blank","title":"Unprocessable Entity","status":422,"detail":"the request body failed validation","invalid-params":[{"name":"age","reason":"must be a positive integer"},{"name":"color","reason":"must be one of green, red or blue"}]}
}

// ExampleProblem_Unwrap shows that the cause travels with the problem for
// errors.Is, and never reaches the client.
func ExampleProblem_Unwrap() {
	p := httpproblem.NotFound("no user with id 42").WithCause(sql.ErrNoRows)

	fmt.Println(errors.Is(p, sql.ErrNoRows))
	fmt.Println(p)

	b, err := json.Marshal(p)
	if err != nil {
		fmt.Println("marshal:", err)
		return
	}
	fmt.Println(strings.Contains(string(b), "no rows"))
	// Output:
	// true
	// 404 Not Found: no user with id 42: sql: no rows in result set
	// false
}
