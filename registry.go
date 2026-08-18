package httpproblem

import (
	"errors"
	"net/http"
	"sync"
)

// Converter turns a domain error into a problem. Returning nil means "I do not
// handle this error after all"; the registry then keeps looking.
type Converter func(err error) *Problem

// Registry maps domain errors to problems. It is the seam between code that
// knows nothing about HTTP and the transport layer.
//
// There is deliberately no package-level default registry: see DECISIONES.md,
// decision 5.
//
// A Registry is safe for concurrent use by multiple goroutines, including
// registration while lookups are in flight.
type Registry struct {
	mu       sync.RWMutex
	rules    []rule
	fallback Converter
}

// rule is one registered mapping, kept in registration order.
type rule struct {
	match   func(err error) bool
	convert Converter
}

// NewRegistry returns an empty registry with the default fallback: a 500
// problem with an empty detail, wrapping the original error as its cause.
func NewRegistry() *Registry {
	return &Registry{fallback: defaultFallback}
}

// defaultFallback answers with a bare 500. It never copies err.Error() into
// the detail: the internal message is for the logs, not for the client.
func defaultFallback(err error) *Problem {
	return New(http.StatusInternalServerError, "")
}

// RegisterIs registers convert for every error that satisfies
// errors.Is(err, target). It returns r so calls can be chained.
//
// It panics if target or convert is nil.
func (r *Registry) RegisterIs(target error, convert Converter) *Registry {
	if target == nil {
		panic("httpproblem: RegisterIs called with a nil target")
	}
	if convert == nil {
		panic("httpproblem: RegisterIs called with a nil converter")
	}

	return r.appendRule(rule{
		match:   func(err error) bool { return errors.Is(err, target) },
		convert: convert,
	})
}

// RegisterAs registers convert for every error that satisfies
// errors.As(err, &target) with target of type E. The converter receives the
// unwrapped, concrete error, so no type assertion is needed in user code.
//
// It is a function rather than a method because Go methods cannot take type
// parameters. It returns r so calls can be chained.
//
// It panics if convert is nil.
func RegisterAs[E error](r *Registry, convert func(err E) *Problem) *Registry {
	if convert == nil {
		panic("httpproblem: RegisterAs called with a nil converter")
	}

	return r.appendRule(rule{
		match: func(err error) bool {
			var target E
			return errors.As(err, &target)
		},
		convert: func(err error) *Problem {
			var target E
			if !errors.As(err, &target) {
				return nil
			}
			return convert(target)
		},
	})
}

// appendRule adds one rule at the end of the list, which is the evaluation
// order. The slice is copied rather than appended in place so that a lookup
// already walking the previous one is unaffected.
func (r *Registry) appendRule(rl rule) *Registry {
	r.mu.Lock()
	defer r.mu.Unlock()

	rules := make([]rule, len(r.rules), len(r.rules)+1)
	copy(rules, r.rules)
	r.rules = append(rules, rl)

	return r
}

// SetFallback replaces the converter used when no rule matches. Passing nil
// restores the default 500 converter. It returns r so calls can be chained.
func (r *Registry) SetFallback(convert Converter) *Registry {
	if convert == nil {
		convert = defaultFallback
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.fallback = convert

	return r
}

// Problem resolves err to a problem.
//
// Resolution order, first hit wins:
//
//  1. err == nil returns nil.
//  2. Rules, in registration order. A rule whose matcher fires but whose
//     converter returns nil is skipped and the walk continues.
//  3. errors.As(err, &p) for *Problem, returned unchanged.
//  4. The fallback converter. If it too returns nil, the built-in 500 problem
//     is used.
//
// In cases 2 and 4 the returned problem is given err as its cause when it does
// not already have one, so the original error stays reachable through
// errors.Is and errors.As. In case 3 the problem is returned untouched.
//
// Problem never returns nil for a non-nil err.
func (r *Registry) Problem(err error) *Problem {
	if err == nil {
		return nil
	}

	r.mu.RLock()
	rules, fallback := r.rules, r.fallback
	r.mu.RUnlock()

	// The converters run outside the lock: they are user code, and one of them
	// may well register another rule.
	for _, rl := range rules {
		if !rl.match(err) {
			continue
		}
		if p := rl.convert(err); p != nil {
			return withCause(p, err)
		}
	}

	// A problem that is already in the chain is returned as it is: attaching
	// err as its cause would build a p -> err -> p chain holding the same
	// problem twice. See DECISIONES.md, decision 7.
	var wrapped *Problem
	if errors.As(err, &wrapped) && wrapped != nil {
		return wrapped
	}

	if fallback != nil {
		if p := fallback(err); p != nil {
			return withCause(p, err)
		}
	}
	return withCause(defaultFallback(err), err)
}

// withCause returns a problem carrying err as its cause, leaving one the
// converter chose in place. It always copies: a converter is free to hand back
// a shared package-level template, which must not grow a cause.
func withCause(p *Problem, err error) *Problem {
	if p.cause != nil {
		return p
	}
	return p.WithCause(err)
}

// WriteError resolves err through r and writes the resulting problem with
// [Write]. A nil err writes nothing and returns [ErrNilProblem].
func (r *Registry) WriteError(w http.ResponseWriter, req *http.Request, err error) error {
	if err == nil {
		return ErrNilProblem
	}
	return Write(w, req, r.Problem(err))
}
