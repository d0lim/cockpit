package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d0lim/cockpit/internal/hub/config"
	"github.com/d0lim/cockpit/internal/ports/porttest"
)

var strictMutations = []porttest.Mutation{
	{"the strict seal setting reaches the hub", "return a zero Seal from Parse", "red: seal.strict: true loads as false", "TestSealStrictLoadsOnlyWhenTheFileSetsItToTrue"},
	{"the strict seal setting is a boolean and nothing else", "decode seal.strict into a string", "red: seal.strict: yes-please loads", "TestSealStrictRefusesAValueThatIsNotABooleanAndAnUnknownSealKey"},
}

func TestStrictMutationRecordMatchesTestsInThisFileBothWays(t *testing.T) {
	porttest.AssertMutationRecord(t, "strict_test.go", strictMutations)
}

func TestSealStrictLoadsOnlyWhenTheFileSetsItToTrue(t *testing.T) {
	absent, err := config.Load(t.TempDir())
	if err != nil || absent.Seal.Strict {
		t.Fatalf("absent file: %+v %v", absent.Seal, err)
	}
	for text, want := range map[string]bool{"limits:\n  keptPool: 2\n": false, "seal:\n  strict: false\n": false, "seal:\n  strict: true\n": true} {
		cfg, err := config.Parse([]byte(text))
		if err != nil || cfg.Seal.Strict != want {
			t.Errorf("%q: strict %v %v, want %v", text, cfg.Seal.Strict, err, want)
		}
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, config.FileName), []byte("seal:\n  strict: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := config.Load(home); err != nil || !cfg.Seal.Strict {
		t.Fatalf("loaded file: %+v %v", cfg.Seal, err)
	}
}

func TestSealStrictRefusesAValueThatIsNotABooleanAndAnUnknownSealKey(t *testing.T) {
	for _, text := range []string{"seal:\n  strict: yes-please\n", "seal:\n  strict: [true]\n", "seal:\n  offline: true\n"} {
		_, err := config.Parse([]byte(text))
		if err == nil || !strings.Contains(err.Error(), "cannot parse as YAML") {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := config.Parse([]byte("seal:\n  strict: true\n")); err != nil {
		t.Fatalf("canary: a boolean seal.strict was refused: %v", err)
	}
}
