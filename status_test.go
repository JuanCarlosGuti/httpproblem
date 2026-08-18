package httpproblem_test

import (
	"net/http"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

func TestNew(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		detail    string
		wantTitle string
	}{
		{"known status", 404, "no user with id 42", "Not Found"},
		{"empty detail", 500, "", "Internal Server Error"},
		// http.StatusText does not know these, so Title stays empty rather
		// than being invented.
		{"unknown status", 599, "raro", ""},
		{"zero status", 0, "boom", ""},
		{"negative status", -1, "", ""},
		{"out of range status", 9999, "", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := httpproblem.New(tc.status, tc.detail)
			if p == nil {
				t.Fatal("New returned nil; it never may")
			}
			if p.Type != "" {
				t.Errorf("Type = %q, want %q (empty, which serialises as about:blank)", p.Type, "")
			}
			if p.Title != tc.wantTitle {
				t.Errorf("Title = %q, want %q (http.StatusText(%d))", p.Title, tc.wantTitle, tc.status)
			}
			if p.Status != tc.status {
				t.Errorf("Status = %d, want %d: New must not validate or clamp", p.Status, tc.status)
			}
			if p.Detail != tc.detail {
				t.Errorf("Detail = %q, want %q", p.Detail, tc.detail)
			}
			if p.Instance != "" {
				t.Errorf("Instance = %q, want %q", p.Instance, "")
			}
			if p.Extensions != nil {
				t.Errorf("Extensions = %#v, want nil", p.Extensions)
			}
			if p.Unwrap() != nil {
				t.Errorf("Unwrap() = %v, want nil", p.Unwrap())
			}
		})
	}
}

func TestNewReturnsIndependentProblems(t *testing.T) {
	a := httpproblem.New(404, "a")
	b := httpproblem.New(404, "b")
	if a == b {
		t.Fatal("New returned the same pointer twice")
	}
	a.Extensions = httpproblem.Extensions{"k": "v"}
	if b.Extensions != nil {
		t.Error("two problems from New share their Extensions map")
	}
}

// TestStatusShortcuts pins the twenty shortcut constructors: the status code
// they carry and the title net/http gives it. A wrong code here is the kind of
// typo no other test would catch.
func TestStatusShortcuts(t *testing.T) {
	tests := []struct {
		name      string
		fn        func(string) *httpproblem.Problem
		status    int
		wantTitle string
	}{
		{"BadRequest", httpproblem.BadRequest, 400, "Bad Request"},
		{"Unauthorized", httpproblem.Unauthorized, 401, "Unauthorized"},
		{"PaymentRequired", httpproblem.PaymentRequired, 402, "Payment Required"},
		{"Forbidden", httpproblem.Forbidden, 403, "Forbidden"},
		{"NotFound", httpproblem.NotFound, 404, "Not Found"},
		{"MethodNotAllowed", httpproblem.MethodNotAllowed, 405, "Method Not Allowed"},
		{"NotAcceptable", httpproblem.NotAcceptable, 406, "Not Acceptable"},
		{"RequestTimeout", httpproblem.RequestTimeout, 408, "Request Timeout"},
		{"Conflict", httpproblem.Conflict, 409, "Conflict"},
		{"Gone", httpproblem.Gone, 410, "Gone"},
		{"PreconditionFailed", httpproblem.PreconditionFailed, 412, "Precondition Failed"},
		{"RequestEntityTooLarge", httpproblem.RequestEntityTooLarge, 413, "Request Entity Too Large"},
		{"UnsupportedMediaType", httpproblem.UnsupportedMediaType, 415, "Unsupported Media Type"},
		{"UnprocessableEntity", httpproblem.UnprocessableEntity, 422, "Unprocessable Entity"},
		{"TooManyRequests", httpproblem.TooManyRequests, 429, "Too Many Requests"},
		{"InternalServerError", httpproblem.InternalServerError, 500, "Internal Server Error"},
		{"NotImplemented", httpproblem.NotImplemented, 501, "Not Implemented"},
		{"BadGateway", httpproblem.BadGateway, 502, "Bad Gateway"},
		{"ServiceUnavailable", httpproblem.ServiceUnavailable, 503, "Service Unavailable"},
		{"GatewayTimeout", httpproblem.GatewayTimeout, 504, "Gateway Timeout"},
	}

	if len(tests) != 20 {
		t.Fatalf("the table has %d rows, want the 20 documented shortcuts", len(tests))
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			const detail = "why it happened"
			got := tc.fn(detail)

			if got.Status != tc.status {
				t.Errorf("%s(...).Status = %d, want %d", tc.name, got.Status, tc.status)
			}
			if got.Title != tc.wantTitle {
				t.Errorf("%s(...).Title = %q, want %q", tc.name, got.Title, tc.wantTitle)
			}
			if got.Detail != detail {
				t.Errorf("%s(...).Detail = %q, want %q", tc.name, got.Detail, detail)
			}

			// The documented title must be the one net/http produces, so the
			// table cannot drift away from the standard library.
			if want := http.StatusText(tc.status); want != tc.wantTitle {
				t.Errorf("http.StatusText(%d) = %q, but the documented title is %q", tc.status, want, tc.wantTitle)
			}

			// Each shortcut must be exactly New with the code fixed.
			want := httpproblem.New(tc.status, detail)
			if string(mustMarshal(t, got)) != string(mustMarshal(t, want)) {
				t.Errorf("%s(%q) produced %s, want the same document as New(%d, %q): %s",
					tc.name, detail, mustMarshal(t, got), tc.status, detail, mustMarshal(t, want))
			}
		})
	}
}
