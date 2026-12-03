package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/harvester/harvester-formal/internal/installer/tlc"
)

func TestReadableReportCLI(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		t.Run(map[bool]string{false: "focused", true: "verbose"}[verbose], func(t *testing.T) {
			src, out := setup(t, func(s string) string {
				return strings.Replace(s, "showNext(c, passwordPanel) // E2E-ROLE-TARGET", "showNext(c, clusterNetworkPanel)", 1)
			})
			for name, body := range map[string]string{
				"hformal.json": fixtureConfig,
				"explain.json": `{"JoinNeverCreateOnly":{"expectation":"Join must not enter Create-only panels.","why":"A Create-only panel is focused in Join mode.","focus":["panel","config_Install_Mode"]}}`,
			} {
				if err := os.WriteFile(filepath.Join(out, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"check", out, "--src", filepath.Dir(src)}
			if verbose {
				// Flags before the positional spec remain supported as well.
				args = []string{"check", "--verbose", "--src", filepath.Dir(src), out}
			}
			code, result := hformal(t, args...)
			if code != 2 {
				t.Fatalf("exit %d, want violation 2:\n%s", code, result)
			}
			for _, want := range []string{"Expected", "Join must not enter Create-only panels.", "Why it failed", "A Create-only panel is focused in Join mode.", "Counterexample path", "addAskRolePanel.Enter handler", filepath.Join(src, "console.go:49"), "source call chain", "not executed counterexample steps"} {
				if !strings.Contains(result, want) {
					t.Errorf("missing %q:\n%s", want, result)
				}
			}
			if verbose {
				if !strings.Contains(result, "Raw TLC output") || !strings.Contains(result, "config_Automatic =") {
					t.Errorf("missing raw evidence:\n%s", result)
				}
			} else if strings.Contains(result, "config_Automatic =") || strings.Contains(result, "TLC2 Version") {
				t.Errorf("default report leaked unrelated atoms:\n%s", result)
			}
		})
	}
}

func TestReportMetadataErrorCLI(t *testing.T) {
	src, out := setup(t, nil)
	if err := os.WriteFile(filepath.Join(out, "hformal.json"), []byte(fixtureConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "explain.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, result := hformal(t, "check", out, "--src", filepath.Dir(src))
	if code != 1 || !strings.Contains(result, filepath.Join(out, "explain.json")) {
		t.Errorf("exit %d, want metadata tool error:\n%s", code, result)
	}
}

func TestBuiltinMetadata(t *testing.T) {
	dir, err := extractBuiltin("installer")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(dir))
	b, err := os.ReadFile(filepath.Join(dir, "explain.json"))
	if err != nil {
		t.Fatal(err)
	}
	var properties map[string]tlc.Property
	if err := json.Unmarshal(b, &properties); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"TypeInvariant", "JoinNeverCreateOnly", "WitnessDiskPage", "InstallOnlyNeverCreateOnly", "EventuallyInstall", "ConfirmReachesInstall", "TitleKept", "LabelKept", "ContentKept"} {
		if properties[name].Expectation == "" || properties[name].Why == "" {
			t.Errorf("missing explanation for %s", name)
		}
	}
}
