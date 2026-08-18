package httpproblem_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

func TestContextWithTraceIDRoundTrip(t *testing.T) {
	ctx := httpproblem.ContextWithTraceID(context.Background(), "01J8Z9Q3M4N5P6R7S8T9V0W1X2")

	got, ok := httpproblem.TraceIDFromContext(ctx)
	if !ok {
		t.Fatal("TraceIDFromContext = _, false; want true")
	}
	if want := "01J8Z9Q3M4N5P6R7S8T9V0W1X2"; got != want {
		t.Errorf("TraceIDFromContext = %q, want %q", got, want)
	}
}

// TestContextWithEmptyTraceID pins the documented distinction between "no id
// stored" and "an empty id stored".
func TestContextWithEmptyTraceID(t *testing.T) {
	ctx := httpproblem.ContextWithTraceID(context.Background(), "")

	got, ok := httpproblem.TraceIDFromContext(ctx)
	if !ok {
		t.Error("TraceIDFromContext after storing \"\" = _, false; want true: an empty id is still an id")
	}
	if got != "" {
		t.Errorf("TraceIDFromContext = %q, want %q", got, "")
	}
}

func TestTraceIDFromContextWithoutOne(t *testing.T) {
	got, ok := httpproblem.TraceIDFromContext(context.Background())
	if ok {
		t.Errorf("TraceIDFromContext(Background()) = %q, true; want \"\", false", got)
	}
	if got != "" {
		t.Errorf("TraceIDFromContext(Background()) = %q, want %q", got, "")
	}
}

// TestTraceIDFromNilContext is checklist case A.5: a nil context is a caller
// bug on the read path, but reading must not crash a handler that is already
// failing.
func TestTraceIDFromNilContext(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("TraceIDFromContext(nil) panicked: %v; it must return (\"\", false)", r)
		}
	}()

	//nolint:staticcheck // passing a nil context is exactly what is under test
	got, ok := httpproblem.TraceIDFromContext(nil)
	if ok || got != "" {
		t.Errorf("TraceIDFromContext(nil) = %q, %t; want \"\", false", got, ok)
	}
}

// TestContextWithTraceIDPanicsOnNilContext is the other half of A.5: on the
// write path a nil context is unrecoverable and must be loud.
func TestContextWithTraceIDPanicsOnNilContext(t *testing.T) {
	// The valid call is asserted in the same test on purpose: on its own,
	// "it panicked" would also be satisfied by a function that panics always.
	t.Run("a real context does not panic", func(t *testing.T) {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("ContextWithTraceID(ctx, \"x\") panicked: %v", r)
			}
		}()
		if ctx := httpproblem.ContextWithTraceID(context.Background(), "x"); ctx == nil {
			t.Error("ContextWithTraceID returned a nil context")
		}
	})

	t.Run("a nil context panics", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Error("ContextWithTraceID(nil, \"x\") did not panic; a nil context must not be accepted")
			}
		}()

		//nolint:staticcheck // passing a nil context is exactly what is under test
		_ = httpproblem.ContextWithTraceID(nil, "x")
	})
}

func TestContextWithTraceIDDoesNotDisturbOtherValues(t *testing.T) {
	type otherKey struct{}

	base := context.WithValue(context.Background(), otherKey{}, "kept")
	ctx := httpproblem.ContextWithTraceID(base, "t-1")

	if got := ctx.Value(otherKey{}); got != "kept" {
		t.Errorf("ctx.Value(otherKey{}) = %v, want %q", got, "kept")
	}
	// The base context must not have been modified.
	if _, ok := httpproblem.TraceIDFromContext(base); ok {
		t.Error("ContextWithTraceID modified the parent context")
	}
	// The last write wins.
	again := httpproblem.ContextWithTraceID(ctx, "t-2")
	if got, _ := httpproblem.TraceIDFromContext(again); got != "t-2" {
		t.Errorf("TraceIDFromContext after a second store = %q, want %q", got, "t-2")
	}
}

func TestWithTraceID(t *testing.T) {
	p := httpproblem.InternalServerError("").WithTraceID("01J8Z9Q3M4N5P6R7S8T9V0W1X2")

	if got, want := p.TraceID(), "01J8Z9Q3M4N5P6R7S8T9V0W1X2"; got != want {
		t.Errorf("TraceID() = %q, want %q", got, want)
	}

	// The member lands at the document root under the documented name.
	want := string(readFixture(t, "valid_trace_id.json"))
	if got := string(mustMarshal(t, p)); got != want {
		t.Errorf("document:\n got %s\nwant %s", got, want)
	}
}

// TestWithTraceIDEmptyRemovesTheMember pins the documented deletion semantics.
func TestWithTraceIDEmptyRemovesTheMember(t *testing.T) {
	p := httpproblem.NotFound("d").WithTraceID("t-1")
	cleared := p.WithTraceID("")

	if got := cleared.TraceID(); got != "" {
		t.Errorf("TraceID() after WithTraceID(\"\") = %q, want %q", got, "")
	}
	if _, present := cleared.Extensions[httpproblem.TraceIDMember]; present {
		t.Errorf("WithTraceID(\"\") left the member in place: %#v", cleared.Extensions)
	}
	body := string(mustMarshal(t, cleared))
	const want = `{"type":"about:blank","title":"Not Found","status":404,"detail":"d"}`
	if body != want {
		t.Errorf("document after WithTraceID(\"\"):\n got %s\nwant %s", body, want)
	}

	// The original keeps its id: builders copy.
	if p.TraceID() != "t-1" {
		t.Errorf("the receiver lost its trace id: %q", p.TraceID())
	}

	// Removing an id that was never there is a no-op, not a panic.
	if got := httpproblem.NotFound("d").WithTraceID("").TraceID(); got != "" {
		t.Errorf("WithTraceID(\"\") on a problem without one gave %q", got)
	}
}

func TestWithTraceIDReplacesThePreviousOne(t *testing.T) {
	p := httpproblem.NotFound("d").WithTraceID("first").WithTraceID("second")

	if got := p.TraceID(); got != "second" {
		t.Errorf("TraceID() = %q, want %q", got, "second")
	}
	if len(p.Extensions) != 1 {
		t.Errorf("len(Extensions) = %d, want 1: the member must be replaced, not duplicated", len(p.Extensions))
	}
}

// TestTraceIDOnNonStringMember covers the documented fallback: a document
// received from a peer may carry anything under "traceId".
func TestTraceIDOnNonStringMember(t *testing.T) {
	tests := []struct {
		name string
		doc  string
	}{
		{"number", `{"traceId":42}`},
		{"object", `{"traceId":{"id":"x"}}`},
		{"array", `{"traceId":["x"]}`},
		{"bool", `{"traceId":true}`},
		{"null", `{"traceId":null}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var p httpproblem.Problem
			if err := json.Unmarshal([]byte(tc.doc), &p); err != nil {
				t.Fatalf("decoding %s: %v", tc.doc, err)
			}
			if got := p.TraceID(); got != "" {
				t.Errorf("TraceID() on %s = %q, want %q: only a JSON string counts", tc.doc, got, "")
			}
		})
	}
}

func TestTraceIDFromDecodedDocument(t *testing.T) {
	p := mustUnmarshal(t, readFixture(t, "valid_trace_id.json"))

	if got, want := p.TraceID(), "01J8Z9Q3M4N5P6R7S8T9V0W1X2"; got != want {
		t.Errorf("TraceID() = %q, want %q", got, want)
	}
}
