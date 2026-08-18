package httpproblem

import (
	"errors"
	"net/http"
)

// Descriptor is a reusable problem type: the stable triple of type URI, title
// and status that RFC 9457 says must not vary between occurrences of the same
// problem. Declare one per problem type and build occurrences from it.
//
//	var OutOfCredit = httpproblem.Descriptor{
//		Type:   "https://example.com/probs/out-of-credit",
//		Title:  "You do not have enough credit",
//		Status: http.StatusForbidden,
//	}
//
// The zero Descriptor is usable and behaves like New(0, detail).
type Descriptor struct {
	// Type is the problem type URI reference. Empty means about:blank.
	Type string
	// Title is the type-scoped summary.
	Title string
	// Status is the HTTP status code for this problem type.
	Status int
}

// New returns an occurrence of the descriptor with the given detail.
//
// Title is d.Title when non-empty, and http.StatusText(d.Status) otherwise.
// Type and Status are copied verbatim; Extensions is nil.
func (d Descriptor) New(detail string) *Problem {
	title := d.Title
	if title == "" {
		title = http.StatusText(d.Status)
	}
	return &Problem{
		Type:   d.Type,
		Title:  title,
		Status: d.Status,
		Detail: detail,
	}
}

// Matches reports whether err is, or wraps, a *Problem whose Type equals
// d.Type. Comparison is exact string equality: no URI normalisation is
// performed. An empty d.Type matches a problem whose Type is empty or
// about:blank, and vice versa. It returns false for a nil err.
func (d Descriptor) Matches(err error) bool {
	if err == nil {
		return false
	}
	var p *Problem
	if !errors.As(err, &p) || p == nil {
		return false
	}
	return typeOrAboutBlank(d.Type) == typeOrAboutBlank(p.Type)
}

// typeOrAboutBlank maps the empty type to its documented meaning, so that the
// two spellings of "no type of its own" compare equal.
func typeOrAboutBlank(uri string) string {
	if uri == "" {
		return TypeAboutBlank
	}
	return uri
}
