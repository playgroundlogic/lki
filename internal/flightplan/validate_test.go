package flightplan_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/playgroundlogic/lki/internal/flightplan"
)

func TestValidate_ExamplesPass(t *testing.T) {
	for _, name := range []string{"example1_json_to_yaml.yaml", "example2_readonly.yaml", "example3_network.yaml"} {
		t.Run(name, func(t *testing.T) {
			fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), name))
			if err != nil {
				t.Fatalf("LoadFile: %v", err)
			}
			err = flightplan.Validate(fp)
			if err == nil {
				return // clean pass
			}
			ve, ok := err.(*flightplan.ValidationError)
			if !ok {
				t.Fatalf("unexpected error type: %T: %v", err, err)
			}
			if ve.HasErrors() {
				t.Errorf("example %s produced validation errors:\n%v", name, ve)
			}
			// Warnings are logged but don't fail the test
			for _, iss := range ve.Issues {
				t.Logf("warning: %s", iss)
			}
		})
	}
}

func TestValidate_MissingQuarry(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "bad_missing_quarry.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	err = flightplan.Validate(fp)
	assertValidationError(t, err, "quarry")
}

func TestValidate_MissingScope(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "bad_missing_scope.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	err = flightplan.Validate(fp)
	assertValidationError(t, err, "scope")
}

func TestValidate_NoAbortConditions(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "bad_no_abort_conditions.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	err = flightplan.Validate(fp)
	assertValidationError(t, err, "abort")
}

func TestValidate_BadDuration(t *testing.T) {
	fp, err := flightplan.LoadFile(filepath.Join(testdataDir(t), "bad_bad_duration.yaml"))
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	err = flightplan.Validate(fp)
	assertValidationError(t, err, "duration")
}

// ── ParseDuration tests ──────────────────────────────────────────────────────

func TestParseDuration(t *testing.T) {
	cases := []struct {
		input   string
		want    time.Duration
		wantErr bool
	}{
		{"10m", 10 * time.Minute, false},
		{"1h30m", 90 * time.Minute, false},
		{"30s", 30 * time.Second, false},
		{"PT5M", 5 * time.Minute, false},
		{"PT1H30M", 90 * time.Minute, false},
		{"PT30S", 30 * time.Second, false},
		{"forever", 0, true},
		{"-5m", 0, true},
		{"", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got, err := flightplan.ParseDuration(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Errorf("ParseDuration(%q): expected error, got %v", tc.input, got)
				}
			} else {
				if err != nil {
					t.Errorf("ParseDuration(%q): unexpected error: %v", tc.input, err)
				} else if got != tc.want {
					t.Errorf("ParseDuration(%q): got %v, want %v", tc.input, got, tc.want)
				}
			}
		})
	}
}

// ── ParseTokenBudget tests ───────────────────────────────────────────────────

func TestParseTokenBudget(t *testing.T) {
	type result struct {
		tokens  int64
		cents   int64
		wantErr bool
	}
	cases := []struct {
		input string
		want  result
	}{
		{"10000", result{tokens: 10000}},
		{"50¢", result{cents: 50}},
		{"1.00", result{cents: 100}},
		{"$1.50", result{cents: 150}},
		{"2USD", result{cents: 200}},
		{"0.50", result{cents: 50}},
		{"unlimited", result{tokens: -1}},
		{"", result{wantErr: true}},
		{"-100", result{wantErr: true}},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			tokens, cents, err := flightplan.ParseTokenBudget(tc.input)
			if tc.want.wantErr {
				if err == nil {
					t.Errorf("ParseTokenBudget(%q): expected error", tc.input)
				}
				return
			}
			if err != nil {
				t.Errorf("ParseTokenBudget(%q): unexpected error: %v", tc.input, err)
				return
			}
			if tokens != tc.want.tokens || cents != tc.want.cents {
				t.Errorf("ParseTokenBudget(%q): got tokens=%d cents=%d, want tokens=%d cents=%d",
					tc.input, tokens, cents, tc.want.tokens, tc.want.cents)
			}
		})
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────────

func assertValidationError(t *testing.T, err error, containing string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected validation error containing %q, got nil", containing)
	}
	ve, ok := err.(*flightplan.ValidationError)
	if !ok {
		t.Fatalf("expected *ValidationError, got %T: %v", err, err)
	}
	if !ve.HasErrors() {
		t.Errorf("expected errors in ValidationError, got only warnings: %v", ve)
	}
	msg := ve.Error()
	if msg == "" {
		t.Error("ValidationError.Error() is empty")
	}
	// Check that at least one issue mentions the expected string
	for _, iss := range ve.Issues {
		if iss.Severity == flightplan.ValidationSeverityError {
			if contains(iss.Field, containing) || contains(iss.Message, containing) {
				return
			}
		}
	}
	t.Errorf("no error issue mentions %q; got: %v", containing, ve)
}

func contains(s, sub string) bool {
	return len(sub) == 0 || len(s) >= len(sub) && (s == sub ||
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}
