package httpproblem

import "context"

// TraceIDMember is the extension member name used for the correlation
// identifier. It is lowerCamelCase to match the extension member style of the
// RFC 9457 examples.
const TraceIDMember = "traceId"

// traceIDKey is the unexported context key type, so no other package can
// collide with it.
type traceIDKey struct{}

// ContextWithTraceID returns a copy of ctx carrying id. An empty id is stored
// as well; it is the caller's job not to store one.
//
// It panics if ctx is nil.
func ContextWithTraceID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		panic("httpproblem: ContextWithTraceID called with a nil context")
	}
	return context.WithValue(ctx, traceIDKey{}, id)
}

// TraceIDFromContext returns the trace id stored in ctx and whether one was
// present. A nil ctx returns ("", false).
func TraceIDFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	id, ok := ctx.Value(traceIDKey{}).(string)
	return id, ok
}

// WithTraceID returns a copy of p carrying id in the [TraceIDMember]
// extension. An empty id removes the member instead.
func (p *Problem) WithTraceID(id string) *Problem {
	if id == "" {
		return p.Without(TraceIDMember)
	}
	return p.With(TraceIDMember, id)
}

// TraceID returns the trace id carried by p, or "" when the member is absent
// or does not hold a JSON string.
func (p *Problem) TraceID() string {
	id, _ := p.Extensions[TraceIDMember].(string)
	return id
}
