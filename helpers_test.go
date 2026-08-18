package httpproblem_test

// Shared helpers for the test suite. Nothing here asserts anything by itself;
// every helper exists because more than one test file needs it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

// fixtureDir holds the RFC 9457 conformance documents. go test runs with the
// package directory as the working directory, so a relative path is correct.
const fixtureDir = "testdata/conformance"

// readFixture returns the bytes of a conformance fixture with any trailing
// newline removed. The canonical goldens are stored without one because
// MarshalJSON does not emit one either; trimming keeps the byte-for-byte
// comparison from depending on how an editor saved the file.
func readFixture(tb testing.TB, name string) []byte {
	tb.Helper()

	b, err := os.ReadFile(filepath.Join(fixtureDir, name))
	if err != nil {
		tb.Fatalf("reading fixture %s: %v", name, err)
	}
	return bytes.TrimRight(b, "\n")
}

// fixtureExists reports whether a fixture file is present.
func fixtureExists(name string) bool {
	_, err := os.Stat(filepath.Join(fixtureDir, name))
	return err == nil
}

// mustMarshal marshals v and fails the test if that is not possible. Use it
// only where the marshalling itself is not what is under test.
func mustMarshal(tb testing.TB, v any) []byte {
	tb.Helper()

	b, err := json.Marshal(v)
	if err != nil {
		tb.Fatalf("json.Marshal(%T) returned an unexpected error: %v", v, err)
	}
	return b
}

// mustUnmarshal decodes a problem document and fails the test if that is not
// possible. Use it only where the decoding itself is not what is under test.
func mustUnmarshal(tb testing.TB, data []byte) *httpproblem.Problem {
	tb.Helper()

	var p httpproblem.Problem
	if err := json.Unmarshal(data, &p); err != nil {
		tb.Fatalf("decoding %s: unexpected error: %v", data, err)
	}
	return &p
}

// memberErrors walks an error tree, including the multi-error trees produced
// by errors.Join, and returns every *httpproblem.MemberError found. Validate
// joins all of its findings, so a test that checks more than one finding needs
// the whole set rather than the first one.
func memberErrors(err error) []*httpproblem.MemberError {
	var found []*httpproblem.MemberError

	var walk func(error)
	walk = func(e error) {
		if e == nil {
			return
		}
		var me *httpproblem.MemberError
		if errors.As(e, &me) {
			// errors.As already descended; record and keep walking from e so
			// that siblings in a join tree are not lost.
			found = append(found, me)
		}
		switch u := e.(type) {
		case interface{ Unwrap() []error }:
			for _, sub := range u.Unwrap() {
				walk(sub)
			}
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		}
	}
	walk(err)

	return dedupeMemberErrors(found)
}

func dedupeMemberErrors(in []*httpproblem.MemberError) []*httpproblem.MemberError {
	seen := make(map[*httpproblem.MemberError]bool, len(in))
	out := make([]*httpproblem.MemberError, 0, len(in))
	for _, me := range in {
		if !seen[me] {
			seen[me] = true
			out = append(out, me)
		}
	}
	return out
}

// hasMemberError reports whether err carries a *MemberError for the given
// member name wrapping the given sentinel.
func hasMemberError(err error, member string, sentinel error) bool {
	for _, me := range memberErrors(err) {
		if me.Member == member && errors.Is(me, sentinel) {
			return true
		}
	}
	return false
}

// describeMemberErrors renders the member errors in a tree for failure
// messages, so a failing test says which findings it did get.
func describeMemberErrors(err error) string {
	mes := memberErrors(err)
	if len(mes) == 0 {
		return "no *MemberError in the tree"
	}
	var buf bytes.Buffer
	for i, me := range mes {
		if i > 0 {
			buf.WriteString("; ")
		}
		buf.WriteString("Member=")
		buf.WriteString(strconvQuote(me.Member))
		buf.WriteString(" Err=")
		if me.Err == nil {
			buf.WriteString("<nil>")
		} else {
			buf.WriteString(me.Err.Error())
		}
	}
	return buf.String()
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// spyWriter is an http.ResponseWriter that records exactly what was done to
// it. httptest.ResponseRecorder cannot distinguish "WriteHeader was never
// called" from "WriteHeader(200) was called", and several Write tests hinge on
// precisely that difference.
type spyWriter struct {
	hdr         http.Header
	code        int
	wroteHeader bool
	body        bytes.Buffer
	writeCalls  int

	// writeErr, when non-nil, is returned by every Write call.
	writeErr error
}

func newSpyWriter() *spyWriter {
	return &spyWriter{hdr: make(http.Header)}
}

func (s *spyWriter) Header() http.Header { return s.hdr }

func (s *spyWriter) WriteHeader(code int) {
	if s.wroteHeader {
		return // net/http ignores the second call; so do we.
	}
	s.wroteHeader = true
	s.code = code
}

func (s *spyWriter) Write(b []byte) (int, error) {
	s.writeCalls++
	if s.writeErr != nil {
		return 0, s.writeErr
	}
	return s.body.Write(b)
}

// untouched reports whether nothing at all reached the writer: no header set,
// no status code, no body write attempted.
func (s *spyWriter) untouched() bool {
	return len(s.hdr) == 0 && !s.wroteHeader && s.writeCalls == 0 && s.body.Len() == 0
}

// describe renders the writer state for failure messages.
func (s *spyWriter) describe() string {
	return "headers=" + strconvQuote(formatHeader(s.hdr)) +
		" wroteHeader=" + boolString(s.wroteHeader) +
		" code=" + itoa(s.code) +
		" writeCalls=" + itoa(s.writeCalls) +
		" body=" + strconvQuote(s.body.String())
}

func formatHeader(h http.Header) string {
	var buf bytes.Buffer
	for k, v := range h {
		if buf.Len() > 0 {
			buf.WriteString(", ")
		}
		buf.WriteString(k)
		buf.WriteString("=")
		for i, s := range v {
			if i > 0 {
				buf.WriteString("|")
			}
			buf.WriteString(s)
		}
	}
	return buf.String()
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}
