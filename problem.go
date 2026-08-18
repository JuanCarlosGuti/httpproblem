package httpproblem

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// TypeAboutBlank is the default value of the "type" member, as defined by
// RFC 9457 section 4.2.1. A problem whose Type is the empty string is
// serialised with this value.
const TypeAboutBlank = "about:blank"

// statusMin and statusMax bound the HTTP status codes RFC 9110 allows.
const (
	statusMin = 100
	statusMax = 599
)

// Problem is an RFC 9457 problem detail.
//
// The zero value is usable: it marshals to {"type":"about:blank"} and its
// Error method returns "about:blank".
//
// Method sets, on purpose:
//
//   - Error and Unwrap have pointer receivers, so only *Problem is an error.
//     Use errors.As(err, &p) with var p *Problem.
//   - MarshalJSON has a value receiver, so both Problem and *Problem marshal
//     correctly, addressable or not.
//   - UnmarshalJSON has a pointer receiver, as it must.
//
// Builder methods (the With* family, Clone and Normalize) never mutate the
// receiver: they return a modified copy. That makes package-level problem
// values safe to share.
//
// A Problem is safe for concurrent use as long as nobody writes to its
// exported fields or to its Extensions map after publication.
type Problem struct {
	// Type is a URI reference identifying the problem type. Empty means
	// [TypeAboutBlank].
	Type string

	// Title is a short, human-readable, type-scoped summary. It should not
	// change from occurrence to occurrence.
	Title string

	// Status is the HTTP status code generated for this occurrence. Zero
	// means "unset" and is omitted from the JSON document.
	Status int

	// Detail is a human-readable explanation specific to this occurrence.
	Detail string

	// Instance is a URI reference identifying this specific occurrence.
	Instance string

	// Extensions holds the extension members. They are serialised at the
	// root of the JSON document, never nested.
	Extensions Extensions

	// cause is the wrapped domain error. It is never serialised.
	cause error

	// deferred holds an error recorded by a builder method (currently only
	// WithExtensions). Validate and MarshalJSON report it.
	deferred error
}

// Error implements the error interface. The format is:
//
//	<status> <title>[: <detail>][: <cause>]
//
// Empty parts are omitted along with their separator. If both status and title
// are empty the type is used as the head, so Error never returns "".
//
// The wrapped cause is appended, mirroring the fmt.Errorf("%w") convention.
// Error is for logs; it is never sent to a client.
func (p *Problem) Error() string {
	var b strings.Builder

	if p.Status != 0 {
		b.WriteString(strconv.Itoa(p.Status))
	}
	if p.Title != "" {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p.Title)
	}
	if b.Len() == 0 {
		// Neither status nor title: the type identifies the problem.
		if p.Type != "" {
			b.WriteString(p.Type)
		} else {
			b.WriteString(TypeAboutBlank)
		}
	}

	if p.Detail != "" {
		b.WriteString(": ")
		b.WriteString(p.Detail)
	}
	if p.cause != nil {
		b.WriteString(": ")
		b.WriteString(p.cause.Error())
	}

	return b.String()
}

// Unwrap returns the wrapped cause, or nil if the problem does not wrap one.
// It makes errors.Is and errors.As traverse into domain errors.
func (p *Problem) Unwrap() error { return p.cause }

// Clone returns a copy of p. The Extensions map is copied; the values it holds
// are shared with the original.
func (p *Problem) Clone() *Problem {
	clone := *p
	clone.Extensions = p.Extensions.Clone()
	return &clone
}

// WithType returns a copy of p with the given type URI reference.
func (p *Problem) WithType(uri string) *Problem {
	clone := p.Clone()
	clone.Type = uri
	return clone
}

// WithTitle returns a copy of p with the given title.
func (p *Problem) WithTitle(title string) *Problem {
	clone := p.Clone()
	clone.Title = title
	return clone
}

// WithStatus returns a copy of p with the given HTTP status code.
func (p *Problem) WithStatus(status int) *Problem {
	clone := p.Clone()
	clone.Status = status
	return clone
}

// WithDetail returns a copy of p with the given detail.
func (p *Problem) WithDetail(detail string) *Problem {
	clone := p.Clone()
	clone.Detail = detail
	return clone
}

// WithInstance returns a copy of p with the given instance URI reference.
func (p *Problem) WithInstance(uri string) *Problem {
	clone := p.Clone()
	clone.Instance = uri
	return clone
}

// WithCause returns a copy of p wrapping err, which becomes reachable through
// Unwrap, errors.Is and errors.As. The cause is never serialised. Passing nil
// clears any previously set cause.
func (p *Problem) WithCause(err error) *Problem {
	clone := p.Clone()
	clone.cause = err
	return clone
}

// With returns a copy of p with the extension member name set to value.
// Passing a nil value stores a JSON null; use [Problem.Without] to remove a
// member. Reserved names are accepted here and rejected at marshal time.
func (p *Problem) With(name string, value any) *Problem {
	clone := p.Clone()
	if clone.Extensions == nil {
		clone.Extensions = make(Extensions, 1)
	}
	clone.Extensions[name] = value
	return clone
}

// Without returns a copy of p with the given extension members removed.
func (p *Problem) Without(names ...string) *Problem {
	clone := p.Clone()
	for _, name := range names {
		delete(clone.Extensions, name)
	}
	return clone
}

// WithExtensions returns a copy of p with the JSON object encoding of v merged
// into its extension members at the document root. Existing members with the
// same name are replaced.
//
// If v does not encode to a JSON object, or cannot be marshalled at all, the
// failure is recorded and returned later by Validate and MarshalJSON.
func (p *Problem) WithExtensions(v any) *Problem {
	clone := p.Clone()
	if v == nil {
		return clone
	}

	members, err := objectMembers(v)
	if err != nil {
		// The first failure is the one reported: a later call must not hide
		// what already went wrong.
		if clone.deferred == nil {
			clone.deferred = &MemberError{Err: err}
		}
		return clone
	}

	if len(members) > 0 && clone.Extensions == nil {
		clone.Extensions = make(Extensions, len(members))
	}
	for name, value := range members {
		clone.Extensions[name] = value
	}
	return clone
}

// StatusCode returns the HTTP status code to use on the wire: Status when it
// is in the 100-599 range, and http.StatusInternalServerError otherwise.
func (p *Problem) StatusCode() int {
	if p.Status >= statusMin && p.Status <= statusMax {
		return p.Status
	}
	return http.StatusInternalServerError
}

// Normalize returns a copy of p ready for transmission:
//
//   - Status is set to [Problem.StatusCode].
//   - If Type is empty or about:blank and Title is empty, Title is set to
//     http.StatusText of that status code.
//
// [Write] calls it, so the body always agrees with the response status line.
func (p *Problem) Normalize() *Problem {
	clone := p.Clone()
	clone.Status = p.StatusCode()
	if clone.Title == "" && (clone.Type == "" || clone.Type == TypeAboutBlank) {
		// http.StatusText returns "" for a code it does not know, and an empty
		// title is better than an invented one.
		clone.Title = http.StatusText(clone.Status)
	}
	return clone
}

// Validate reports every RFC-level defect it finds, joined with errors.Join,
// or nil when the problem is well formed. See the Err* sentinels.
func (p *Problem) Validate() error {
	var found []error

	if p.deferred != nil {
		found = append(found, p.deferred)
	}
	if p.Status != 0 && (p.Status < statusMin || p.Status > statusMax) {
		found = append(found, &MemberError{Member: MemberStatus, Err: ErrInvalidStatus})
	}
	if err := p.Extensions.Validate(); err != nil {
		found = append(found, err)
	}

	return errors.Join(found...)
}
