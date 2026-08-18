package httpproblem_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/juancgutierrezh/httpproblem"
)

// The round-trip invariants from the README, verified against the shared
// fixtures in testdata/conformance:
//
//	R1  Marshal(Unmarshal(b)) == b, byte for byte, for every canonical document.
//	R2  Applying the cycle twice gives the same bytes as applying it once.
//	R3  Unmarshal(Marshal(Unmarshal(b))) is DeepEqual to Unmarshal(b).
//	R4  A 20-digit integer and a 34-digit decimal survive unchanged.

// goldenFor returns the file whose bytes the canonical output of name must
// equal: either a sibling <name>.canonical.json, or name itself.
func goldenFor(name string) string {
	if strings.HasSuffix(name, ".canonical.json") {
		return name
	}
	canonical := strings.TrimSuffix(name, ".json") + ".canonical.json"
	if fixtureExists(canonical) {
		return canonical
	}
	return name
}

func validFixtures(tb testing.TB) []string {
	tb.Helper()

	matches, err := filepath.Glob(filepath.Join(fixtureDir, "valid_*.json"))
	if err != nil {
		tb.Fatalf("globbing fixtures: %v", err)
	}
	// Guard against a silently empty run: a test that inspects nothing cannot
	// fail, and this suite leans on these files.
	if len(matches) < 9 {
		tb.Fatalf("found %d valid_*.json fixtures in %s, want at least 9; the fixture directory is missing or the glob is wrong",
			len(matches), fixtureDir)
	}

	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, filepath.Base(m))
	}
	return names
}

// TestRoundTripFixtures covers R1, R2 and R3 in one pass over every valid
// fixture.
func TestRoundTripFixtures(t *testing.T) {
	for _, name := range validFixtures(t) {
		t.Run(name, func(t *testing.T) {
			input := readFixture(t, name)
			golden := readFixture(t, goldenFor(name))

			var p httpproblem.Problem
			if err := json.Unmarshal(input, &p); err != nil {
				t.Fatalf("decoding %s: %v", name, err)
			}

			// R1: the canonical form must equal the golden byte for byte.
			once, err := json.Marshal(&p)
			if err != nil {
				t.Fatalf("marshalling the problem decoded from %s: %v", name, err)
			}
			if !bytes.Equal(once, golden) {
				t.Errorf("canonical form of %s does not match %s:\n got %s\nwant %s",
					name, goldenFor(name), once, golden)
			}

			// R2: idempotence.
			var second httpproblem.Problem
			if err := json.Unmarshal(once, &second); err != nil {
				t.Fatalf("re-decoding the canonical form of %s: %v", name, err)
			}
			twice, err := json.Marshal(&second)
			if err != nil {
				t.Fatalf("re-marshalling %s: %v", name, err)
			}
			if !bytes.Equal(twice, once) {
				t.Errorf("the round trip is not idempotent for %s:\n first %s\nsecond %s", name, once, twice)
			}

			// R3: structural equality across the cycle.
			if !reflect.DeepEqual(&p, &second) {
				t.Errorf("Unmarshal(Marshal(Unmarshal(b))) differs structurally from Unmarshal(b) for %s:\n"+
					" first  = %#v\n second = %#v", name, p, second)
			}
		})
	}
}

// TestNumberPrecisionSurvivesRoundTrip is R4. If anyone swaps json.Number for
// float64 in the decoder, this is the test that must go red. See
// DECISIONES.md, decision 2.
func TestNumberPrecisionSurvivesRoundTrip(t *testing.T) {
	const (
		wantCount = "12345678901234567890"                 // 20 digits, beyond float64 integer precision
		wantRatio = "0.1000000000000000055511151231257827" // 34 digits
	)

	input := readFixture(t, "valid_number_precision.json")

	p := mustUnmarshal(t, input)

	count, ok := p.Extensions["count"].(json.Number)
	if !ok {
		t.Fatalf("Extensions[\"count\"] has type %T, want json.Number: with float64 the 20-digit "+
			"integer loses precision", p.Extensions["count"])
	}
	if count.String() != wantCount {
		t.Errorf("Extensions[\"count\"] = %s, want %s", count, wantCount)
	}

	ratio, ok := p.Extensions["ratio"].(json.Number)
	if !ok {
		t.Fatalf("Extensions[\"ratio\"] has type %T, want json.Number", p.Extensions["ratio"])
	}
	if ratio.String() != wantRatio {
		t.Errorf("Extensions[\"ratio\"] = %s, want %s", ratio, wantRatio)
	}

	got := mustMarshal(t, p)
	if !bytes.Equal(got, input) {
		t.Errorf("the 20-digit integer or the 34-digit decimal changed on the way out:\n got %s\nwant %s", got, input)
	}
}

// TestInvalidFixtures maps every invalid_*.json to the failure it must produce.
// invalid_malformed_json.json is the odd one out on purpose: a syntax error is
// encoding/json's to report, not one of this package's sentinels.
func TestInvalidFixtures(t *testing.T) {
	tests := []struct {
		file     string
		sentinel error  // nil means "no package sentinel is expected"
		member   string // checked when sentinel is a *MemberError sentinel
	}{
		{"invalid_not_an_object.json", httpproblem.ErrNotAnObject, ""},
		{"invalid_status_is_string.json", httpproblem.ErrWrongType, httpproblem.MemberStatus},
		{"invalid_status_is_fractional.json", httpproblem.ErrWrongType, httpproblem.MemberStatus},
		{"invalid_title_is_array.json", httpproblem.ErrWrongType, httpproblem.MemberTitle},
		{"invalid_type_is_number.json", httpproblem.ErrWrongType, httpproblem.MemberType},
		{"invalid_malformed_json.json", nil, ""},
	}

	matches, err := filepath.Glob(filepath.Join(fixtureDir, "invalid_*.json"))
	if err != nil {
		t.Fatalf("globbing fixtures: %v", err)
	}
	if len(matches) != len(tests) {
		t.Errorf("there are %d invalid_*.json fixtures but %d expectations; every fixture must be covered",
			len(matches), len(tests))
	}

	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			// The method is called directly: for the malformed fixture,
			// json.Unmarshal would reject the syntax before reaching it, and
			// the assertion would say nothing about this package.
			var p httpproblem.Problem
			err := p.UnmarshalJSON(readFixture(t, tc.file))
			if err == nil {
				t.Fatalf("decoding %s = nil error, want a rejection", tc.file)
			}

			if tc.sentinel == nil {
				var syntax *json.SyntaxError
				if !errors.As(err, &syntax) {
					t.Errorf("decoding %s = %v (%T), want a *json.SyntaxError", tc.file, err, err)
				}
				if errors.Is(err, httpproblem.ErrNotAnObject) {
					t.Errorf("decoding %s = %v, want a syntax error rather than ErrNotAnObject", tc.file, err)
				}
				return
			}

			if !errors.Is(err, tc.sentinel) {
				t.Errorf("decoding %s = %v, want errors.Is(..., %v)", tc.file, err, tc.sentinel)
			}
			if tc.member != "" && !hasMemberError(err, tc.member, tc.sentinel) {
				t.Errorf("decoding %s: want *MemberError{Member:%q}; got %s", tc.file, tc.member, describeMemberErrors(err))
			}
		})
	}
}

// TestCanonicalFixturesAreCanonical is a fixture self-check: every file used as
// a golden must already be in canonical form (compact, no trailing newline).
// It keeps a badly edited golden from quietly weakening the round-trip test.
func TestCanonicalFixturesAreCanonical(t *testing.T) {
	for _, name := range validFixtures(t) {
		golden := goldenFor(name)
		if golden != name {
			continue // name is an input-only fixture; it may be pretty-printed.
		}
		b := readFixture(t, name)
		var compact bytes.Buffer
		if err := json.Compact(&compact, b); err != nil {
			t.Errorf("golden %s is not valid JSON: %v", name, err)
			continue
		}
		if !bytes.Equal(compact.Bytes(), b) {
			t.Errorf("golden %s is not compact; goldens are compared byte for byte", name)
		}
	}
}
