package httpproblem_test

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

// ---------------------------------------------------------------------------
// Domain errors used by the registry tests
// ---------------------------------------------------------------------------

var (
	errUserNotFound = errors.New("user not found")
	errQuota        = errors.New("quota exceeded")
)

// quotaError is a pointer-receiver domain error carrying data the converter
// needs to read without a type assertion.
type quotaError struct{ Limit int }

func (e *quotaError) Error() string { return fmt.Sprintf("quota of %d exceeded", e.Limit) }

// valueError is a value-receiver domain error, to cover RegisterAs with a
// non-pointer type parameter.
type valueError struct{ Field string }

func (e valueError) Error() string { return "invalid field " + e.Field }

// timeoutError implements the timeouter interface below.
type timeoutError struct{ Op string }

func (e timeoutError) Error() string { return "timeout on " + e.Op }
func (e timeoutError) Timeout() bool { return true }

// timeouter is an interface type parameter for RegisterAs. It embeds error
// because RegisterAs constrains E to error.
type timeouter interface {
	error
	Timeout() bool
}

// ---------------------------------------------------------------------------
// Invariants
// ---------------------------------------------------------------------------

func TestRegistryProblemOfNilIsNil(t *testing.T) {
	reg := httpproblem.NewRegistry()
	if got := reg.Problem(nil); got != nil {
		t.Errorf("Problem(nil) = %#v, want nil", got)
	}
}

// TestRegistryAlwaysResolvesNonNilErrors is the cheap property test of
// checklist case G.47: whatever comes in, something comes out.
func TestRegistryAlwaysResolvesNonNilErrors(t *testing.T) {
	reg := httpproblem.NewRegistry()
	reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
		return httpproblem.NotFound("no user")
	})
	// A rule that always matches but never converts: it must never be able to
	// swallow an error.
	reg.RegisterIs(errQuota, func(error) *httpproblem.Problem { return nil })

	errs := []error{
		errors.New("bare"),
		errUserNotFound,
		errQuota,
		fmt.Errorf("wrapped: %w", errUserNotFound),
		fmt.Errorf("a: %w", fmt.Errorf("b: %w", fmt.Errorf("c: %w", errQuota))),
		&quotaError{Limit: 10},
		valueError{Field: "age"},
		timeoutError{Op: "read"},
		httpproblem.NotFound("already a problem"),
		fmt.Errorf("wrapping a problem: %w", httpproblem.Gone("gone")),
		errors.Join(errUserNotFound, errQuota),
		sql.ErrNoRows,
		&httpproblem.MemberError{Member: "x", Err: httpproblem.ErrWrongType},
	}

	for _, err := range errs {
		got := reg.Problem(err)
		if got == nil {
			t.Errorf("Problem(%v) = nil; a non-nil error must always resolve to a problem", err)
			continue
		}
		if code := got.StatusCode(); code < 100 || code > 599 {
			t.Errorf("Problem(%v).StatusCode() = %d, outside 100-599", err, code)
		}
	}
}

// ---------------------------------------------------------------------------
// Rule ordering
// ---------------------------------------------------------------------------

// TestRegistryRulesRunInRegistrationOrder is checklist case G.38.
func TestRegistryRulesRunInRegistrationOrder(t *testing.T) {
	t.Run("two rules that both match", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		// Both matchers fire for a wrapped errUserNotFound.
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
			return httpproblem.NotFound("first rule")
		})
		httpproblem.RegisterAs(reg, func(err *quotaError) *httpproblem.Problem {
			return httpproblem.TooManyRequests("second rule")
		})
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
			return httpproblem.Gone("third rule")
		})

		got := reg.Problem(fmt.Errorf("loading: %w", errUserNotFound))
		if got.Detail != "first rule" {
			t.Errorf("Detail = %q, want %q: the first matching rule wins", got.Detail, "first rule")
		}
	})

	t.Run("RegisterIs and RegisterAs share one ordered list", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		// The As rule is registered first, so it must win over the Is rule
		// even though both match a *quotaError wrapping errQuota.
		httpproblem.RegisterAs(reg, func(err *quotaError) *httpproblem.Problem {
			return httpproblem.TooManyRequests("by type")
		})
		reg.RegisterIs(errQuota, func(error) *httpproblem.Problem {
			return httpproblem.Forbidden("by sentinel")
		})

		got := reg.Problem(fmt.Errorf("charging: %w", &quotaError{Limit: 10}))
		if got.Detail != "by type" {
			t.Errorf("Detail = %q, want %q: RegisterIs and RegisterAs share a single ordered list",
				got.Detail, "by type")
		}
	})

	t.Run("the same target twice", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
			return httpproblem.NotFound("first")
		})
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
			return httpproblem.Gone("second")
		})

		if got := reg.Problem(errUserNotFound); got.Detail != "first" {
			t.Errorf("Detail = %q, want %q: registering a target twice is allowed and the first wins",
				got.Detail, "first")
		}
	})
}

// TestRegistryConverterReturningNilContinues is checklist case G.39, all three
// continuations.
func TestRegistryConverterReturningNilContinues(t *testing.T) {
	t.Run("continues to the next rule", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem { return nil })
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
			return httpproblem.Gone("second rule")
		})

		if got := reg.Problem(errUserNotFound); got.Detail != "second rule" {
			t.Errorf("Detail = %q, want %q", got.Detail, "second rule")
		}
	})

	t.Run("continues to the wrapped problem", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem { return nil })

		wrapped := httpproblem.Gone("explicit problem")
		err := fmt.Errorf("loading: %w", errors.Join(errUserNotFound, wrapped))

		got := reg.Problem(err)
		if got != wrapped {
			t.Errorf("Problem returned %#v, want the wrapped *Problem itself (%p)", got, wrapped)
		}
	})

	t.Run("continues to the fallback", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem { return nil })

		got := reg.Problem(errUserNotFound)
		if got.StatusCode() != http.StatusInternalServerError {
			t.Errorf("StatusCode() = %d, want 500 from the default fallback", got.StatusCode())
		}
	})
}

// TestRegistryRulesRunBeforeTheWrappedProblem is checklist case G.40 and pins
// DECISIONES.md decision 7. If someone reorders the resolution steps so that
// errors.As runs first, this test must go red.
func TestRegistryRulesRunBeforeTheWrappedProblem(t *testing.T) {
	reg := httpproblem.NewRegistry()
	// A deliberately broad rule: everything that is any error at all.
	httpproblem.RegisterAs(reg, func(err error) *httpproblem.Problem {
		return httpproblem.ServiceUnavailable("degraded mode")
	})

	explicit := httpproblem.Gone("explicit problem")
	got := reg.Problem(fmt.Errorf("handling: %w", explicit))

	if got == explicit {
		t.Fatal("the wrapped *Problem won over a registered rule; the rules must run first " +
			"(DECISIONES.md, decision 7)")
	}
	if got.Detail != "degraded mode" || got.StatusCode() != http.StatusServiceUnavailable {
		t.Errorf("Problem = %s, want the 503 produced by the broad rule", got.Error())
	}
}

// ---------------------------------------------------------------------------
// The wrapped *Problem path
// ---------------------------------------------------------------------------

// TestRegistryReturnsAWrappedProblemUntouched is checklist case G.41: same
// pointer, no cause added.
func TestRegistryReturnsAWrappedProblemUntouched(t *testing.T) {
	reg := httpproblem.NewRegistry()
	p := httpproblem.NotFound("no user with id 42")

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"bare", p},
		{"wrapped once", fmt.Errorf("loading user: %w", p)},
		{"wrapped twice", fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", p))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := reg.Problem(tc.err)
			if got != p {
				t.Fatalf("Problem returned a different object (%#v); the wrapped *Problem must come back as is", got)
			}
			if got.Unwrap() != nil {
				t.Errorf("Unwrap() = %v, want nil: no cause may be attached on this path, "+
					"it would produce a p -> err -> p chain", got.Unwrap())
			}
		})
	}
}

// ---------------------------------------------------------------------------
// RegisterIs
// ---------------------------------------------------------------------------

// TestRegisterIsMatchesThroughWrappers is checklist case G.42.
func TestRegisterIsMatchesThroughWrappers(t *testing.T) {
	reg := httpproblem.NewRegistry()
	reg.RegisterIs(sql.ErrNoRows, func(error) *httpproblem.Problem {
		return httpproblem.NotFound("the resource does not exist")
	})

	errs := []error{
		sql.ErrNoRows,
		fmt.Errorf("one: %w", sql.ErrNoRows),
		fmt.Errorf("two: %w", fmt.Errorf("one: %w", sql.ErrNoRows)),
		fmt.Errorf("three: %w", fmt.Errorf("two: %w", fmt.Errorf("one: %w", sql.ErrNoRows))),
		errors.Join(errors.New("other"), sql.ErrNoRows),
	}

	for _, err := range errs {
		got := reg.Problem(err)
		if got.StatusCode() != http.StatusNotFound {
			t.Errorf("Problem(%v) = %d, want 404: RegisterIs matches with errors.Is", err, got.StatusCode())
		}
	}
}

func TestRegisterIsReturnsTheRegistryForChaining(t *testing.T) {
	reg := httpproblem.NewRegistry()

	got := reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
		return httpproblem.NotFound("d")
	}).RegisterIs(errQuota, func(error) *httpproblem.Problem {
		return httpproblem.TooManyRequests("d")
	}).SetFallback(nil)

	if got != reg {
		t.Errorf("chained registration returned %p, want the registry itself (%p)", got, reg)
	}
	if code := reg.Problem(errQuota).StatusCode(); code != http.StatusTooManyRequests {
		t.Errorf("the chained rule was not registered: StatusCode() = %d, want 429", code)
	}
}

func TestRegisterIsPanics(t *testing.T) {
	// A valid registration in the same test, so that "it panicked" cannot be
	// satisfied by a function that panics unconditionally.
	t.Run("valid arguments do not panic", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("RegisterIs with valid arguments panicked: %v", r)
			}
		}()
		httpproblem.NewRegistry().RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
			return httpproblem.NotFound("d")
		})
	})

	t.Run("nil target", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Error("RegisterIs(nil, fn) did not panic; a nil target matches nothing useful")
			}
		}()
		httpproblem.NewRegistry().RegisterIs(nil, func(error) *httpproblem.Problem { return nil })
	})

	t.Run("nil converter", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Error("RegisterIs(target, nil) did not panic")
			}
		}()
		httpproblem.NewRegistry().RegisterIs(errUserNotFound, nil)
	})
}

// ---------------------------------------------------------------------------
// RegisterAs
// ---------------------------------------------------------------------------

// TestRegisterAsPassesTheConcreteError is checklist case G.43: the converter
// receives the unwrapped, concrete value, so it can read a field directly.
func TestRegisterAsPassesTheConcreteError(t *testing.T) {
	reg := httpproblem.NewRegistry()
	httpproblem.RegisterAs(reg, func(err *quotaError) *httpproblem.Problem {
		// No type assertion: that is the whole point of RegisterAs.
		return httpproblem.TooManyRequests("the period quota is exhausted").With("limit", err.Limit)
	})

	original := &quotaError{Limit: 100}
	got := reg.Problem(fmt.Errorf("charging account: %w", original))

	body := string(mustMarshal(t, got))
	const want = `{"type":"about:blank","title":"Too Many Requests","status":429,` +
		`"detail":"the period quota is exhausted","limit":100}`
	if body != want {
		t.Errorf("document:\n got %s\nwant %s", body, want)
	}
	if !errors.Is(got, original) {
		t.Error("the original error is not reachable from the resolved problem")
	}
}

// TestRegisterAsTypeParameters is checklist case G.44: pointer, value and
// interface type parameters.
func TestRegisterAsTypeParameters(t *testing.T) {
	t.Run("pointer type", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		httpproblem.RegisterAs(reg, func(err *quotaError) *httpproblem.Problem {
			return httpproblem.TooManyRequests(err.Error())
		})

		if got := reg.Problem(&quotaError{Limit: 5}); got.StatusCode() != http.StatusTooManyRequests {
			t.Errorf("StatusCode() = %d, want 429", got.StatusCode())
		}
		// A different concrete type must not match.
		if got := reg.Problem(valueError{Field: "age"}); got.StatusCode() != http.StatusInternalServerError {
			t.Errorf("StatusCode() = %d, want the 500 fallback for an unrelated type", got.StatusCode())
		}
	})

	t.Run("value type", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		httpproblem.RegisterAs(reg, func(err valueError) *httpproblem.Problem {
			return httpproblem.BadRequest("invalid " + err.Field)
		})

		got := reg.Problem(fmt.Errorf("validating: %w", valueError{Field: "age"}))
		if got.Detail != "invalid age" {
			t.Errorf("Detail = %q, want %q", got.Detail, "invalid age")
		}
	})

	t.Run("interface type", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		httpproblem.RegisterAs(reg, func(err timeouter) *httpproblem.Problem {
			if !err.Timeout() {
				return nil
			}
			return httpproblem.GatewayTimeout("the upstream did not answer in time")
		})

		got := reg.Problem(fmt.Errorf("calling upstream: %w", timeoutError{Op: "read"}))
		if got.StatusCode() != http.StatusGatewayTimeout {
			t.Errorf("StatusCode() = %d, want 504: errors.As must accept an interface type parameter",
				got.StatusCode())
		}
		// An error that does not implement the interface falls through.
		if got := reg.Problem(errors.New("plain")); got.StatusCode() != http.StatusInternalServerError {
			t.Errorf("StatusCode() = %d, want the 500 fallback", got.StatusCode())
		}
	})
}

func TestRegisterAsPanicsOnNilConverter(t *testing.T) {
	t.Run("a real converter does not panic", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("RegisterAs with a real converter panicked: %v", r)
			}
		}()
		httpproblem.RegisterAs(httpproblem.NewRegistry(), func(err *quotaError) *httpproblem.Problem {
			return httpproblem.TooManyRequests("d")
		})
	})

	t.Run("a nil converter panics", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Error("RegisterAs(r, nil) did not panic")
			}
		}()
		httpproblem.RegisterAs[*quotaError](httpproblem.NewRegistry(), nil)
	})
}

func TestRegisterAsReturnsTheRegistry(t *testing.T) {
	reg := httpproblem.NewRegistry()
	got := httpproblem.RegisterAs(reg, func(err *quotaError) *httpproblem.Problem {
		return httpproblem.TooManyRequests("d")
	})
	if got != reg {
		t.Errorf("RegisterAs returned %p, want the registry itself (%p)", got, reg)
	}
}

// ---------------------------------------------------------------------------
// Causes
// ---------------------------------------------------------------------------

// TestRegistryAttachesTheOriginalErrorAsCause covers the "cases 2 and 4" rule.
func TestRegistryAttachesTheOriginalErrorAsCause(t *testing.T) {
	t.Run("from a rule", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
			return httpproblem.NotFound("no user")
		})

		err := fmt.Errorf("loading user 42: %w", errUserNotFound)
		got := reg.Problem(err)

		if !errors.Is(got, errUserNotFound) {
			t.Error("errors.Is(problem, errUserNotFound) = false; the original error must stay reachable")
		}
		if got.Unwrap() == nil {
			t.Error("Unwrap() = nil, want the original error as the cause")
		}
	})

	t.Run("from the fallback", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		err := errors.New("something internal")

		got := reg.Problem(err)
		if !errors.Is(got, err) {
			t.Error("errors.Is(problem, err) = false; the fallback must carry the original error")
		}
	})
}

// TestRegistryDoesNotOverwriteAnExistingCause is checklist case G.48.
func TestRegistryDoesNotOverwriteAnExistingCause(t *testing.T) {
	other := errors.New("the cause the converter chose")

	reg := httpproblem.NewRegistry()
	reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
		return httpproblem.NotFound("no user").WithCause(other)
	})

	got := reg.Problem(errUserNotFound)

	if got.Unwrap() != other {
		t.Errorf("Unwrap() = %v, want %v: an existing cause must not be replaced", got.Unwrap(), other)
	}
	if !errors.Is(got, other) {
		t.Error("errors.Is(problem, other) = false")
	}
}

// TestRegistryDoesNotContaminateASharedTemplate is checklist case G.51.
func TestRegistryDoesNotContaminateASharedTemplate(t *testing.T) {
	// A package-level problem shared by every call, as a real converter would
	// have it.
	template := httpproblem.TooManyRequests("slow down")
	before := string(mustMarshal(t, template))

	reg := httpproblem.NewRegistry()
	reg.RegisterIs(errQuota, func(error) *httpproblem.Problem { return template })

	for i := 0; i < 100; i++ {
		err := fmt.Errorf("call %d: %w", i, errQuota)
		got := reg.Problem(err)
		if !errors.Is(got, errQuota) {
			t.Fatalf("iteration %d: the original error is not reachable", i)
		}
		if got == template {
			t.Fatalf("iteration %d: the registry handed back the shared template with a cause attached; "+
				"it must copy before attaching one", i)
		}
	}

	if template.Unwrap() != nil {
		t.Errorf("the shared template ended up with a cause: %v", template.Unwrap())
	}
	if got := string(mustMarshal(t, template)); got != before {
		t.Errorf("the shared template changed:\n got %s\nwant %s", got, before)
	}
}

// ---------------------------------------------------------------------------
// Fallback
// ---------------------------------------------------------------------------

// TestDefaultFallback is checklist case G.45, including the information-leak
// check: the internal message must never reach the document.
func TestDefaultFallback(t *testing.T) {
	reg := httpproblem.NewRegistry()
	err := errors.New("pq: relation \"users\" does not exist")

	got := reg.Problem(err)

	if got.Status != http.StatusInternalServerError {
		t.Errorf("Status = %d, want 500", got.Status)
	}
	if got.Title != "Internal Server Error" {
		t.Errorf("Title = %q, want %q", got.Title, "Internal Server Error")
	}
	if got.Type != "" && got.Type != httpproblem.TypeAboutBlank {
		t.Errorf("Type = %q, want the about:blank default", got.Type)
	}
	if got.Detail != "" {
		t.Errorf("Detail = %q, want the empty string: the fallback must never copy err.Error()", got.Detail)
	}
	if !errors.Is(got, err) {
		t.Error("errors.Is(problem, err) = false; the fallback must keep the error reachable for logging")
	}

	body := string(mustMarshal(t, got))
	if strings.Contains(body, "relation") || strings.Contains(body, "pq:") {
		t.Errorf("the internal error message leaked into the document: %s", body)
	}
}

func TestSetFallback(t *testing.T) {
	t.Run("replaces the default", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.SetFallback(func(err error) *httpproblem.Problem {
			return httpproblem.ServiceUnavailable("try again later")
		})

		got := reg.Problem(errors.New("boom"))
		if got.StatusCode() != http.StatusServiceUnavailable || got.Detail != "try again later" {
			t.Errorf("Problem = %s, want the custom fallback", got.Error())
		}
	})

	t.Run("nil restores the default", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.SetFallback(func(err error) *httpproblem.Problem {
			return httpproblem.ServiceUnavailable("custom")
		})
		reg.SetFallback(nil)

		got := reg.Problem(errors.New("boom"))
		if got.StatusCode() != http.StatusInternalServerError || got.Detail != "" {
			t.Errorf("Problem = %s, want the default 500 fallback with an empty detail", got.Error())
		}
	})

	t.Run("a fallback returning nil still yields a 500", func(t *testing.T) {
		reg := httpproblem.NewRegistry()
		reg.SetFallback(func(err error) *httpproblem.Problem { return nil })

		got := reg.Problem(errors.New("boom"))
		if got == nil {
			t.Fatal("Problem = nil; the built-in 500 must take over when the fallback declines")
		}
		if got.StatusCode() != http.StatusInternalServerError {
			t.Errorf("StatusCode() = %d, want 500", got.StatusCode())
		}
	})
}

// ---------------------------------------------------------------------------
// WriteError
// ---------------------------------------------------------------------------

func TestRegistryWriteError(t *testing.T) {
	reg := httpproblem.NewRegistry()
	reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
		return httpproblem.NotFound("no user with that id")
	})

	w := newSpyWriter()
	err := fmt.Errorf("loading user 42: %w", errUserNotFound)

	if got := reg.WriteError(w, nil, err); got != nil {
		t.Fatalf("WriteError = %v, want nil", got)
	}

	if w.code != http.StatusNotFound {
		t.Errorf("WriteHeader(%d), want WriteHeader(404)", w.code)
	}
	if got := w.Header().Get("Content-Type"); got != httpproblem.MediaType {
		t.Errorf("Content-Type = %q, want %q", got, httpproblem.MediaType)
	}
	want := `{"type":"about:blank","title":"Not Found","status":404,"detail":"no user with that id"}` + "\n"
	if got := w.body.String(); got != want {
		t.Errorf("body:\n got %q\nwant %q", got, want)
	}
	// The cause attached by the registry must not be serialised.
	if strings.Contains(w.body.String(), "loading user 42") {
		t.Errorf("the wrapped error message leaked into the body: %s", w.body.String())
	}
}

func TestRegistryWriteErrorWithNilError(t *testing.T) {
	reg := httpproblem.NewRegistry()
	w := newSpyWriter()

	err := reg.WriteError(w, nil, nil)
	if !errors.Is(err, httpproblem.ErrNilProblem) {
		t.Errorf("WriteError(w, nil, nil) = %v, want errors.Is(..., ErrNilProblem)", err)
	}
	if !w.untouched() {
		t.Errorf("WriteError(w, nil, nil) touched the writer: %s", w.describe())
	}
}

func TestRegistryWriteErrorUsesTheRequestTraceID(t *testing.T) {
	reg := httpproblem.NewRegistry()
	w := newSpyWriter()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r = r.WithContext(httpproblem.ContextWithTraceID(r.Context(), "t-42"))

	if err := reg.WriteError(w, r, errors.New("boom")); err != nil {
		t.Fatalf("WriteError = %v, want nil", err)
	}

	want := `{"type":"about:blank","title":"Internal Server Error","status":500,"traceId":"t-42"}` + "\n"
	if got := w.body.String(); got != want {
		t.Errorf("body:\n got %q\nwant %q", got, want)
	}
}

// ---------------------------------------------------------------------------
// Concurrency
// ---------------------------------------------------------------------------

// TestRegistryIsSafeForConcurrentUse is checklist case G.50. Run it with -race;
// without the detector it only proves that nothing deadlocks.
func TestRegistryIsSafeForConcurrentUse(t *testing.T) {
	reg := httpproblem.NewRegistry()
	reg.RegisterIs(errUserNotFound, func(error) *httpproblem.Problem {
		return httpproblem.NotFound("no user")
	})

	const readers, writers = 32, 8

	var wg sync.WaitGroup
	wg.Add(readers + writers)

	for i := 0; i < readers; i++ {
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				err := fmt.Errorf("reader %d call %d: %w", i, j, errUserNotFound)
				if got := reg.Problem(err); got == nil {
					t.Errorf("reader %d: Problem returned nil", i)
					return
				}
			}
		}(i)
	}

	for i := 0; i < writers; i++ {
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				target := fmt.Errorf("writer %d rule %d", i, j)
				reg.RegisterIs(target, func(error) *httpproblem.Problem {
					return httpproblem.Conflict("registered while queries were in flight")
				})
				reg.SetFallback(nil)
			}
		}(i)
	}

	wg.Wait()
}
