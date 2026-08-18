package httpproblem

import "net/http"

// InvalidParamsMember is the extension member name used for field-level
// validation failures.
//
// No RFC standardises a validation extension: RFC 9457 registers problem
// types, not extension members. The hyphenated "invalid-params" spelling, with
// objects of "name" and "reason", is the de facto convention established by
// the worked example in RFC 7807 section 3, and it is what existing clients
// already look for.
const InvalidParamsMember = "invalid-params"

// InvalidParam is a single field-level validation failure.
//
// There is deliberately no field carrying the rejected value: echoing user
// input back in an error body is how passwords and tokens end up in logs and
// browser consoles. See DECISIONES.md, decision 6.
type InvalidParam struct {
	// Name identifies the offending parameter. Any convention works — a form
	// field name, a dotted path, a JSON Pointer — as long as it is stable.
	Name string `json:"name"`
	// Reason is a human-readable explanation of why it was rejected.
	Reason string `json:"reason"`
}

// ValidationProblem returns a 422 Unprocessable Entity problem carrying params
// in the [InvalidParamsMember] extension.
//
// Type is left empty (about:blank) and Title is "Unprocessable Entity", so
// callers can attach their own problem type with [Problem.WithType]. With no
// params the extension member is absent.
func ValidationProblem(detail string, params ...InvalidParam) *Problem {
	return New(http.StatusUnprocessableEntity, detail).WithInvalidParams(params...)
}

// WithInvalidParams returns a copy of p whose [InvalidParamsMember] extension
// is replaced by params. It replaces rather than appends. Calling it with no
// params removes the member.
func (p *Problem) WithInvalidParams(params ...InvalidParam) *Problem {
	if len(params) == 0 {
		return p.Without(InvalidParamsMember)
	}
	// The variadic slice belongs to the caller, who may keep writing to it.
	stored := make([]InvalidParam, len(params))
	copy(stored, params)
	return p.With(InvalidParamsMember, stored)
}

// InvalidParams returns the field-level failures carried by p.
//
// It returns (nil, nil) when the member is absent. It returns a *[MemberError]
// when the member is present but does not decode into a []InvalidParam, which
// is what happens with a hand-written document that got the shape wrong.
func (p *Problem) InvalidParams() ([]InvalidParam, error) {
	if _, ok := p.Extensions[InvalidParamsMember]; !ok {
		return nil, nil
	}

	var params []InvalidParam
	if err := p.Extensions.Decode(InvalidParamsMember, &params); err != nil {
		return nil, err
	}
	return params, nil
}
