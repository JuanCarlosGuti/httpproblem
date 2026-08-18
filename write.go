package httpproblem

import "net/http"

// MediaType is the media type registered by RFC 9457. No charset parameter is
// added: JSON is UTF-8 by definition (RFC 8259 section 8.1).
const MediaType = "application/problem+json"

// Write serialises p to w as an RFC 9457 problem document.
//
// What it does, in order:
//
//  1. Returns [ErrNilProblem] if p is nil, without touching w.
//  2. Copies p with [Problem.Normalize], so the "status" member always equals
//     the status code of the response.
//  3. If r is non-nil, its context carries a trace id (see
//     [ContextWithTraceID]) and the copy has no "traceId" member yet, adds it.
//  4. Marshals the copy into a buffer. On failure nothing is written to w: no
//     header, no status code, no body. The marshalling error is returned.
//  5. Sets Content-Type to [MediaType] and X-Content-Type-Options to nosniff,
//     calls WriteHeader with [Problem.StatusCode], and writes the compact JSON
//     followed by a single "\n".
//
// r may be nil; it is only read, never written to. The error from w.Write, if
// any, is returned.
func Write(w http.ResponseWriter, r *http.Request, p *Problem) error {
	if p == nil {
		return ErrNilProblem
	}

	out := p.Normalize()

	if r != nil {
		if _, present := out.Extensions[TraceIDMember]; !present {
			// The second return value is what decides: an id deliberately
			// stored as "" is still an id, and the problem's own one wins.
			if id, ok := TraceIDFromContext(r.Context()); ok {
				out = out.With(TraceIDMember, id)
			}
		}
	}

	body, err := out.MarshalJSON()
	if err != nil {
		return err
	}
	body = append(body, '\n')

	header := w.Header()
	header.Set("Content-Type", MediaType)
	header.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(out.StatusCode())

	_, err = w.Write(body)
	return err
}
