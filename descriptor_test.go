package httpproblem_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

func TestDescriptorNew(t *testing.T) {
	tests := []struct {
		name      string
		d         httpproblem.Descriptor
		detail    string
		wantType  string
		wantTitle string
		wantCode  int
	}{
		{
			"full descriptor",
			httpproblem.Descriptor{
				Type:   "https://example.com/probs/out-of-credit",
				Title:  "You do not have enough credit",
				Status: http.StatusForbidden,
			},
			"balance is 30",
			"https://example.com/probs/out-of-credit", "You do not have enough credit", 403,
		},
		{
			// With no title of its own, the status phrase is used.
			"title falls back to StatusText",
			httpproblem.Descriptor{Type: "urn:x", Status: http.StatusConflict},
			"d",
			"urn:x", "Conflict", 409,
		},
		{
			// http.StatusText(599) is "", so the title stays empty.
			"unknown status leaves the title empty",
			httpproblem.Descriptor{Type: "urn:x", Status: 599},
			"d",
			"urn:x", "", 599,
		},
		{
			// Type and Status are copied verbatim, out of range or not.
			"out of range status is copied verbatim",
			httpproblem.Descriptor{Type: "urn:x", Status: 9999},
			"d",
			"urn:x", "", 9999,
		},
		{
			"zero descriptor",
			httpproblem.Descriptor{},
			"x",
			"", "", 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.d.New(tc.detail)
			if p == nil {
				t.Fatal("Descriptor.New returned nil")
			}
			if p.Type != tc.wantType {
				t.Errorf("Type = %q, want %q", p.Type, tc.wantType)
			}
			if p.Title != tc.wantTitle {
				t.Errorf("Title = %q, want %q", p.Title, tc.wantTitle)
			}
			if p.Status != tc.wantCode {
				t.Errorf("Status = %d, want %d", p.Status, tc.wantCode)
			}
			if p.Detail != tc.detail {
				t.Errorf("Detail = %q, want %q", p.Detail, tc.detail)
			}
			if p.Extensions != nil {
				t.Errorf("Extensions = %#v, want nil", p.Extensions)
			}
		})
	}
}

// TestZeroDescriptorEqualsNewZero is checklist case I.64.
func TestZeroDescriptorEqualsNewZero(t *testing.T) {
	got := httpproblem.Descriptor{}.New("x")
	want := httpproblem.New(0, "x")

	if string(mustMarshal(t, got)) != string(mustMarshal(t, want)) {
		t.Errorf("Descriptor{}.New(\"x\") = %s, want the same document as New(0, \"x\") = %s",
			mustMarshal(t, got), mustMarshal(t, want))
	}
	if got.Error() != want.Error() {
		t.Errorf("Error() = %q, want %q", got.Error(), want.Error())
	}
}

func TestDescriptorNewReturnsIndependentOccurrences(t *testing.T) {
	d := httpproblem.Descriptor{Type: "urn:x", Status: 409}

	a := d.New("first").With("k", 1)
	b := d.New("second")

	if b.Extensions != nil {
		t.Error("two occurrences of the same descriptor share their Extensions map")
	}
	if a.Detail == b.Detail {
		t.Errorf("both occurrences have Detail %q; New must not share state", a.Detail)
	}
}

func TestDescriptorMatches(t *testing.T) {
	tests := []struct {
		name     string
		descType string
		err      error
		want     bool
	}{
		{
			"exact type",
			"https://example.com/probs/x",
			(&httpproblem.Problem{Type: "https://example.com/probs/x"}),
			true,
		},
		{
			"different type",
			"https://example.com/probs/x",
			(&httpproblem.Problem{Type: "https://example.com/probs/y"}),
			false,
		},
		{
			// String equality, no URI normalisation: case matters.
			"case differs",
			"http://example.com/X",
			(&httpproblem.Problem{Type: "http://example.com/x"}),
			false,
		},
		{
			"trailing slash differs",
			"http://example.com/x",
			(&httpproblem.Problem{Type: "http://example.com/x/"}),
			false,
		},
		{"empty descriptor type against about:blank", "", (&httpproblem.Problem{Type: "about:blank"}), true},
		{"about:blank descriptor against empty type", "about:blank", (&httpproblem.Problem{Type: ""}), true},
		{"empty against empty", "", (&httpproblem.Problem{}), true},
		{"about:blank against about:blank", "about:blank", (&httpproblem.Problem{Type: "about:blank"}), true},
		{"empty descriptor type against an own type", "", (&httpproblem.Problem{Type: "urn:x"}), false},
		{"own descriptor type against about:blank", "urn:x", (&httpproblem.Problem{Type: "about:blank"}), false},
		{
			"problem wrapped in another error",
			"urn:x",
			fmt.Errorf("saving: %w", &httpproblem.Problem{Type: "urn:x"}),
			true,
		},
		{
			"problem wrapped twice",
			"urn:x",
			fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", &httpproblem.Problem{Type: "urn:x"})),
			true,
		},
		{
			"problem reachable as the cause of another problem",
			"urn:inner",
			httpproblem.NotFound("d").WithCause(&httpproblem.Problem{Type: "urn:inner"}),
			// The outer problem is found first by errors.As, and its type is
			// "" rather than "urn:inner".
			false,
		},
		{"nil error", "urn:x", nil, false},
		{"plain error", "urn:x", errors.New("boom"), false},
		{"empty descriptor against a plain error", "", errors.New("boom"), false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := httpproblem.Descriptor{Type: tc.descType}
			if got := d.Matches(tc.err); got != tc.want {
				t.Errorf("Descriptor{Type:%q}.Matches(%v) = %t, want %t", tc.descType, tc.err, got, tc.want)
			}
		})
	}
}

func TestDescriptorMatchesItsOwnOccurrences(t *testing.T) {
	d := httpproblem.Descriptor{
		Type:   "https://example.com/probs/out-of-credit",
		Title:  "You do not have enough credit",
		Status: http.StatusForbidden,
	}
	other := httpproblem.Descriptor{Type: "https://example.com/probs/other"}

	p := d.New("balance is 30")
	wrapped := fmt.Errorf("charging account 42: %w", p)

	if !d.Matches(p) {
		t.Error("a descriptor does not match the occurrence it built")
	}
	if !d.Matches(wrapped) {
		t.Error("a descriptor does not match its occurrence through a wrapper")
	}
	if other.Matches(wrapped) {
		t.Error("an unrelated descriptor matched")
	}
}
