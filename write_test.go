package httpproblem_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

func newRequestWithTraceID(id string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/users/42?token=secret", nil)
	return r.WithContext(httpproblem.ContextWithTraceID(r.Context(), id))
}

// ---------------------------------------------------------------------------
// Headers and body
// ---------------------------------------------------------------------------

func TestWriteHeaders(t *testing.T) {
	w := newSpyWriter()

	if err := httpproblem.Write(w, nil, httpproblem.NotFound("no user with id 42")); err != nil {
		t.Fatalf("Write = %v, want nil", err)
	}

	// No charset parameter: JSON is UTF-8 by definition.
	if got := w.Header().Get("Content-Type"); got != httpproblem.MediaType {
		t.Errorf("Content-Type = %q, want %q exactly (no charset parameter)", got, httpproblem.MediaType)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want %q", got, "nosniff")
	}
	// net/http computes Content-Length; setting it by hand is how a body and a
	// header end up disagreeing.
	if got, present := w.Header()["Content-Length"]; present {
		t.Errorf("Content-Length = %v, want it unset: net/http handles it", got)
	}
	if !w.wroteHeader {
		t.Error("WriteHeader was never called")
	}
}

// TestWriteBodyIsCompactJSONPlusOneNewline is checklist case H.54. It compares
// bytes on purpose: a test that decodes the body cannot see a missing or a
// duplicated trailing newline.
func TestWriteBodyIsCompactJSONPlusOneNewline(t *testing.T) {
	p := httpproblem.NotFound("no user with id 42").WithInstance("/requests/9f2c")

	w := newSpyWriter()
	if err := httpproblem.Write(w, nil, p); err != nil {
		t.Fatalf("Write = %v, want nil", err)
	}

	want := string(readFixture(t, "valid_about_blank_full.json")) + "\n"
	if got := w.body.String(); got != want {
		t.Errorf("body:\n got %q\nwant %q", got, want)
	}

	// And MarshalJSON, by contrast, must not carry the newline.
	if got := string(mustMarshal(t, p)); got+"\n" != want {
		t.Errorf("MarshalJSON = %q; Write's body must be exactly that plus one \\n", got)
	}
}

// TestWriteStatusMatchesTheBody is checklist case H.53 and the RFC 9457 MUST
// from section 3.1: the response status line and the "status" member can never
// disagree.
func TestWriteStatusMatchesTheBody(t *testing.T) {
	tests := []struct {
		status   int
		wantCode int
		wantBody string
	}{
		{0, 500, `{"type":"about:blank","title":"Internal Server Error","status":500}`},
		{-5, 500, `{"type":"about:blank","title":"Internal Server Error","status":500}`},
		{99, 500, `{"type":"about:blank","title":"Internal Server Error","status":500}`},
		{200, 200, `{"type":"about:blank","title":"OK","status":200}`},
		{404, 404, `{"type":"about:blank","title":"Not Found","status":404}`},
		// http.StatusText(599) is "": no title is invented.
		{599, 599, `{"type":"about:blank","status":599}`},
		{600, 500, `{"type":"about:blank","title":"Internal Server Error","status":500}`},
		{9999, 500, `{"type":"about:blank","title":"Internal Server Error","status":500}`},
	}

	for _, tc := range tests {
		t.Run(itoa(tc.status), func(t *testing.T) {
			w := newSpyWriter()
			p := &httpproblem.Problem{Status: tc.status}

			if err := httpproblem.Write(w, nil, p); err != nil {
				t.Fatalf("Write = %v, want nil", err)
			}
			if w.code != tc.wantCode {
				t.Errorf("WriteHeader(%d), want WriteHeader(%d)", w.code, tc.wantCode)
			}
			if got, want := w.body.String(), tc.wantBody+"\n"; got != want {
				t.Errorf("body:\n got %q\nwant %q", got, want)
			}
		})
	}
}

// TestWriteNormalisesTitle is checklist case H.59.
func TestWriteNormalisesTitle(t *testing.T) {
	tests := []struct {
		name string
		p    *httpproblem.Problem
		want string
	}{
		{
			"about:blank gets the status phrase",
			&httpproblem.Problem{Status: 404},
			`{"type":"about:blank","title":"Not Found","status":404}`,
		},
		{
			"an own type keeps its empty title",
			&httpproblem.Problem{Type: "https://example.com/probs/x", Status: 404},
			`{"type":"https://example.com/probs/x","status":404}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := newSpyWriter()
			if err := httpproblem.Write(w, nil, tc.p); err != nil {
				t.Fatalf("Write = %v, want nil", err)
			}
			if got, want := w.body.String(), tc.want+"\n"; got != want {
				t.Errorf("body:\n got %q\nwant %q", got, want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Nil problem
// ---------------------------------------------------------------------------

// TestWriteNilProblemTouchesNothing is checklist case H.55: all three of the
// header map, the status code and the body must stay untouched.
func TestWriteNilProblemTouchesNothing(t *testing.T) {
	t.Run("spy writer", func(t *testing.T) {
		w := newSpyWriter()

		err := httpproblem.Write(w, nil, nil)
		if !errors.Is(err, httpproblem.ErrNilProblem) {
			t.Errorf("Write(w, nil, nil) = %v, want errors.Is(..., ErrNilProblem)", err)
		}
		if !w.untouched() {
			t.Errorf("Write(w, nil, nil) touched the writer: %s", w.describe())
		}
	})

	t.Run("httptest recorder", func(t *testing.T) {
		rec := httptest.NewRecorder()

		if err := httpproblem.Write(rec, nil, nil); !errors.Is(err, httpproblem.ErrNilProblem) {
			t.Errorf("Write = %v, want errors.Is(..., ErrNilProblem)", err)
		}
		if rec.Code != http.StatusOK {
			t.Errorf("recorder Code = %d, want the untouched default %d", rec.Code, http.StatusOK)
		}
		if len(rec.Header()) != 0 {
			t.Errorf("recorder headers = %v, want none", rec.Header())
		}
		if rec.Body.Len() != 0 {
			t.Errorf("recorder body = %q, want empty", rec.Body.String())
		}
	})
}

// ---------------------------------------------------------------------------
// Marshalling failures
// ---------------------------------------------------------------------------

// TestWriteMarshalFailureWritesNothing is checklist case H.56. The spy is
// required here: httptest.ResponseRecorder reports Code 200 whether or not
// WriteHeader was ever called, so it cannot tell the two apart.
func TestWriteMarshalFailureWritesNothing(t *testing.T) {
	tests := []struct {
		name string
		p    *httpproblem.Problem
		want error
	}{
		{"reserved extension name", httpproblem.NotFound("d").With(httpproblem.MemberStatus, 1), httpproblem.ErrReservedMember},
		{"empty extension name", httpproblem.NotFound("d").With("", 1), httpproblem.ErrEmptyMemberName},
		{"unmarshalable extension value", httpproblem.NotFound("d").With("bad", make(chan int)), nil},
		{"deferred WithExtensions failure", httpproblem.NotFound("d").WithExtensions([]int{1}), nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := newSpyWriter()

			err := httpproblem.Write(w, nil, tc.p)
			if err == nil {
				t.Fatal("Write = nil, want the marshalling error")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("Write = %v, want errors.Is(..., %v)", err, tc.want)
			}
			if !w.untouched() {
				t.Errorf("Write wrote to the response after a marshalling failure: %s", w.describe())
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Request handling
// ---------------------------------------------------------------------------

func TestWriteAcceptsANilRequest(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Write with a nil request panicked: %v", r)
		}
	}()

	w := newSpyWriter()
	if err := httpproblem.Write(w, nil, httpproblem.NotFound("d")); err != nil {
		t.Fatalf("Write = %v, want nil", err)
	}
	if w.body.Len() == 0 {
		t.Error("nothing was written")
	}
}

// TestWriteTraceID is checklist case H.58, all four rows.
func TestWriteTraceID(t *testing.T) {
	t.Run("added from the request context", func(t *testing.T) {
		w := newSpyWriter()
		if err := httpproblem.Write(w, newRequestWithTraceID("t-ctx"), httpproblem.NotFound("d")); err != nil {
			t.Fatalf("Write = %v, want nil", err)
		}
		want := `{"type":"about:blank","title":"Not Found","status":404,"detail":"d","traceId":"t-ctx"}` + "\n"
		if got := w.body.String(); got != want {
			t.Errorf("body:\n got %q\nwant %q", got, want)
		}
	})

	t.Run("the problem's own id wins", func(t *testing.T) {
		w := newSpyWriter()
		p := httpproblem.NotFound("d").WithTraceID("t-problem")
		if err := httpproblem.Write(w, newRequestWithTraceID("t-ctx"), p); err != nil {
			t.Fatalf("Write = %v, want nil", err)
		}
		want := `{"type":"about:blank","title":"Not Found","status":404,"detail":"d","traceId":"t-problem"}` + "\n"
		if got := w.body.String(); got != want {
			t.Errorf("body:\n got %q\nwant %q; the id already on the problem must not be overwritten", got, want)
		}
	})

	t.Run("no id in the context", func(t *testing.T) {
		w := newSpyWriter()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if err := httpproblem.Write(w, r, httpproblem.NotFound("d")); err != nil {
			t.Fatalf("Write = %v, want nil", err)
		}
		want := `{"type":"about:blank","title":"Not Found","status":404,"detail":"d"}` + "\n"
		if got := w.body.String(); got != want {
			t.Errorf("body:\n got %q\nwant %q", got, want)
		}
	})

	t.Run("nil request", func(t *testing.T) {
		w := newSpyWriter()
		if err := httpproblem.Write(w, nil, httpproblem.NotFound("d")); err != nil {
			t.Fatalf("Write = %v, want nil", err)
		}
		want := `{"type":"about:blank","title":"Not Found","status":404,"detail":"d"}` + "\n"
		if got := w.body.String(); got != want {
			t.Errorf("body:\n got %q\nwant %q", got, want)
		}
	})

	t.Run("an empty id stored in the context is still added", func(t *testing.T) {
		// Ambiguity resolved deliberately. TraceIDFromContext reports
		// ("", true) here, and step 3 of Write is documented in terms of that
		// second return value ("if it returns (id, true) ... add it"), so the
		// member is emitted empty. The other reading -- implement step 3 as
		// WithTraceID(id), which deletes on "" -- would omit the member. The
		// literal wording wins because ContextWithTraceID is documented as
		// storing an empty id on purpose and leaving the judgement to the
		// caller.
		w := newSpyWriter()
		if err := httpproblem.Write(w, newRequestWithTraceID(""), httpproblem.NotFound("d")); err != nil {
			t.Fatalf("Write = %v, want nil", err)
		}
		want := `{"type":"about:blank","title":"Not Found","status":404,"detail":"d","traceId":""}` + "\n"
		if got := w.body.String(); got != want {
			t.Errorf("body:\n got %q\nwant %q", got, want)
		}
	})
}

// TestWriteDoesNotFillInstance pins DECISIONES.md decision 4: the request URL
// carries a query string, and it must not end up inside an error body.
func TestWriteDoesNotFillInstance(t *testing.T) {
	w := newSpyWriter()
	r := newRequestWithTraceID("t-1")

	if err := httpproblem.Write(w, r, httpproblem.NotFound("d")); err != nil {
		t.Fatalf("Write = %v, want nil", err)
	}
	body := w.body.String()
	if strings.Contains(body, "instance") || strings.Contains(body, "token=secret") {
		t.Errorf("Write filled in \"instance\" from the request URL: %s", body)
	}
}

// TestWriteDoesNotMutateTheProblem is checklist case H.60.
func TestWriteDoesNotMutateTheProblem(t *testing.T) {
	// A problem with everything Write is tempted to change: an unset status, an
	// empty title and no trace id.
	p := &httpproblem.Problem{Detail: "d"}
	before := string(mustMarshal(t, p))

	w := newSpyWriter()
	if err := httpproblem.Write(w, newRequestWithTraceID("t-1"), p); err != nil {
		t.Fatalf("Write = %v, want nil", err)
	}

	if got := string(mustMarshal(t, p)); got != before {
		t.Errorf("Write mutated the problem it was given:\n got %s\nwant %s", got, before)
	}
	if p.Status != 0 || p.Title != "" {
		t.Errorf("Write normalised in place: Status = %d, Title = %q", p.Status, p.Title)
	}
	if p.Extensions != nil {
		t.Errorf("Write added the trace id to the caller's problem: %#v", p.Extensions)
	}
}

// ---------------------------------------------------------------------------
// Failures from the ResponseWriter
// ---------------------------------------------------------------------------

func TestWritePropagatesWriteErrors(t *testing.T) {
	boom := errors.New("connection reset by peer")
	w := newSpyWriter()
	w.writeErr = boom

	err := httpproblem.Write(w, nil, httpproblem.NotFound("d"))
	if !errors.Is(err, boom) {
		t.Errorf("Write = %v, want the error returned by ResponseWriter.Write (%v)", err, boom)
	}
	// The headers were already committed at that point, which is expected.
	if !w.wroteHeader {
		t.Error("WriteHeader was not called before the body write")
	}
}

// ---------------------------------------------------------------------------
// End to end through net/http
// ---------------------------------------------------------------------------

func TestWriteThroughAHandler(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := httpproblem.Forbidden("Your current balance is 30, but that costs 50.").
			WithType("https://example.com/probs/out-of-credit").
			WithTitle("You do not have enough credit.")
		if err := httpproblem.Write(w, r, p); err != nil {
			t.Errorf("Write inside the handler = %v, want nil", err)
		}
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/account/12345", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	res := rec.Result()
	defer res.Body.Close()
	if got := res.Header.Get("Content-Type"); got != httpproblem.MediaType {
		t.Errorf("Content-Type = %q, want %q", got, httpproblem.MediaType)
	}

	want := `{"type":"https://example.com/probs/out-of-credit","title":"You do not have enough credit.",` +
		`"status":403,"detail":"Your current balance is 30, but that costs 50."}` + "\n"
	if got := rec.Body.String(); got != want {
		t.Errorf("body:\n got %q\nwant %q", got, want)
	}
}
