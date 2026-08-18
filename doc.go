// Package httpproblem implements RFC 9457, "Problem Details for HTTP APIs"
// (which obsoletes RFC 7807), for Go HTTP servers.
//
// A [Problem] carries the five standard members defined by the RFC — type,
// title, status, detail and instance — plus any number of extension members
// that are serialised at the root of the JSON document, as the RFC requires.
// [Problem] is also a Go error: it implements error and Unwrap, so a problem
// can wrap a domain error and still be found with errors.Is and errors.As.
//
// The typical server flow is:
//
//	p := httpproblem.NotFound("no user with id 42")
//	_ = httpproblem.Write(w, r, p)
//
// which writes the document with Content-Type application/problem+json and an
// HTTP status code that is guaranteed to match the "status" member of the body.
//
// To map domain errors that know nothing about HTTP, use a [Registry]. It
// resolves errors through errors.Is and errors.As, so wrapped errors are
// handled without any special casing.
//
// The package depends on the standard library only.
package httpproblem
