package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/harvester/harvester-formal/internal/installer/tlc"
)

const fixture = "../../internal/installer/analyzer/testdata/fixture"

// setup copies the fixture into src/ (Go) and out/ (hand-written specs),
// applying edit to console.go.
func setup(t *testing.T, edit func(string) string) (src, out string) {
	t.Helper()
	if _, err := os.Stat(tlc.DefaultJar()); err != nil {
		t.Skip("tla2tools.jar not found")
	}
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("java not found")
	}
	root := t.TempDir()
	src, out = filepath.Join(root, "src"), filepath.Join(root, "installer")
	os.MkdirAll(src, 0o755)
	os.MkdirAll(out, 0o755)
	for _, n := range []string{"Properties.tla", "MC.cfg"} {
		b, err := os.ReadFile(filepath.Join(fixture, n))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(out, n), b, 0o644)
	}
	b, err := os.ReadFile(filepath.Join(fixture, "console.go"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if edit != nil {
		if got = edit(got); got == string(b) {
			t.Fatal("edit changed nothing")
		}
	}
	os.WriteFile(filepath.Join(src, "console.go"), []byte(got), 0o644)
	return src, out
}

func hformal(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	code := run(args, &buf, &buf)
	return code, buf.String()
}

const fixtureConfig = `{"dir": "src", "entry": "layoutInstall", "nav": "showNext", "fixed": ["alreadyInstalled"]}`

func analyzeCheck(t *testing.T, edit func(string) string) (int, string) {
	t.Helper()
	src, out := setup(t, edit)
	os.WriteFile(filepath.Join(out, "hformal.json"), []byte(fixtureConfig), 0o644)
	return hformal(t, "check", out, "--src", filepath.Dir(src))
}

const stateSwitchFixture = "testdata/state_switch"

func stateSwitchCheck(t *testing.T, edit func(string) string) (int, string) {
	t.Helper()
	if _, err := os.Stat(tlc.DefaultJar()); err != nil {
		t.Skip("tla2tools.jar not found")
	}
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("java not found")
	}
	root := t.TempDir()
	src, out := filepath.Join(root, "src"), filepath.Join(root, "installer")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Properties.tla", "MC.cfg", "hformal.json"} {
		b, err := os.ReadFile(filepath.Join(stateSwitchFixture, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(stateSwitchFixture, "console.go"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(b)
	if edit != nil {
		source = edit(source)
	}
	if err := os.WriteFile(filepath.Join(src, "console.go"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return hformal(t, "check", out, "--src", root)
}

func TestWitnessDiskPageInvariant(t *testing.T) {
	code, out := stateSwitchCheck(t, func(s string) string {
		return strings.Replace(s, "return showNext(c, diskPanel) // STATE-SWITCH-WITNESS", "return showNext(c, diskPanel, dataDiskPanel) // STATE-SWITCH-WITNESS", 1)
	})
	if code != 2 {
		t.Fatalf("exit %d, want 2:\n%s", code, out)
	}
	for _, want := range []string{"invariant WitnessDiskPage", "Role", "RoleWitness"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestFixturePasses(t *testing.T) {
	code, s := analyzeCheck(t, nil)
	if code != 0 || !strings.Contains(s, "no error") {
		t.Errorf("exit %d:\n%s", code, s)
	}
}

func TestRemovedEnterDeadlocks(t *testing.T) {
	code, s := analyzeCheck(t, func(s string) string {
		i := strings.Index(s, "// E2E-REMOVE-START")
		j := strings.Index(s, "// E2E-REMOVE-END")
		return s[:i] + s[j+len("// E2E-REMOVE-END"):]
	})
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	for _, want := range []string{"TLC deadlock", "[Deadlock]", "diskPanel: no transition enabled", "registered @ ", "passwordPanel -Enter-> diskPanel  console.go:83"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
}

func TestJoinViolation(t *testing.T) {
	code, s := analyzeCheck(t, func(s string) string {
		return strings.Replace(s, "showNext(c, passwordPanel) // E2E-ROLE-TARGET", "showNext(c, clusterNetworkPanel)", 1)
	})
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	for _, want := range []string{"invariant JoinNeverCreateOnly", "Mode  ", "ModeJoin", "askRolePanel -Enter-> clusterNetworkPanel  console.go:49"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
}

func TestMissingConfig(t *testing.T) {
	code, s := hformal(t, "check", t.TempDir(), "--src", t.TempDir())
	if code != 1 || !strings.Contains(s, "hformal.json") {
		t.Errorf("exit %d:\n%s", code, s)
	}
}

func TestMissingSourceDir(t *testing.T) {
	out := t.TempDir()
	os.WriteFile(filepath.Join(out, "hformal.json"), []byte(`{"dir": "nope", "entry": "layoutInstall", "nav": "showNext"}`), 0o644)
	code, s := hformal(t, "analyze", out, "--src", t.TempDir())
	if code != 1 || !strings.Contains(s, "--src") {
		t.Errorf("exit %d:\n%s", code, s)
	}
}

func TestAnalyzeUsage(t *testing.T) {
	if code, _ := hformal(t, "analyze"); code == 0 {
		t.Error("analyze with no dir should fail")
	}
	if code, _ := hformal(t, "bogus"); code == 0 {
		t.Error("unknown command should fail")
	}
}

// A loop the user can never leave (disk Enter goes back to password) is not a
// deadlock; EventuallyInstall catches it, here already in the initial state.
func TestTrapViolatesEventuallyInstall(t *testing.T) {
	code, s := analyzeCheck(t, func(s string) string {
		return strings.Replace(s, "return showNext(c, installPanel)", "return showNext(c, passwordPanel)", 1)
	})
	if code != 2 {
		t.Errorf("exit %d, want 2", code)
	}
	for _, want := range []string{"invariant EventuallyInstall", "1. start at askCreatePanel  console.go:23", "Mode"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q:\n%s", want, s)
		}
	}
}

// Nav.cfg runs after MC.cfg under VIEW navVars and must still report its violations.
func TestNavCfgViolatesEventuallyInstall(t *testing.T) {
	src, out := setup(t, func(s string) string {
		return strings.Replace(s, "return showNext(c, installPanel)", "return showNext(c, passwordPanel)", 1)
	})
	os.WriteFile(filepath.Join(out, "hformal.json"), []byte(fixtureConfig), 0o644)
	os.WriteFile(filepath.Join(out, "MC.cfg"), []byte("SPECIFICATION Spec\nINVARIANTS TypeInvariant\n"), 0o644)
	os.WriteFile(filepath.Join(out, "Nav.cfg"), []byte("SPECIFICATION Spec\nVIEW navVars\nINVARIANTS EventuallyInstall\n"), 0o644)
	code, s := hformal(t, "check", out, "--src", filepath.Dir(src))
	if code != 2 || !strings.Contains(s, "invariant EventuallyInstall") {
		t.Errorf("exit %d, want EventuallyInstall violation:\n%s", code, s)
	}
}

// Changing source text must fail the matching *Kept invariant.
func TestTextChangeViolates(t *testing.T) {
	for _, c := range []struct{ from, to, inv string }{
		{"Choose installation mode", "Pick a mode", "TitleKept"},
		{"noteLabel   = \"Password\"", "noteLabel   = \"Pass\"", "LabelKept"},
		{"Installing Harvester", "Installing", "ContentKept"},
	} {
		code, s := analyzeCheck(t, func(s string) string { return strings.Replace(s, c.from, c.to, 1) })
		if code != 2 || !strings.Contains(s, "invariant "+c.inv) {
			t.Errorf("%s: exit %d:\n%s", c.inv, code, s)
		}
	}
}

// A bare binary runs the embedded component; it fails only on the missing source dir.
func TestBuiltinComponent(t *testing.T) {
	code, s := hformal(t, "analyze", "installer", "--src", t.TempDir())
	if code != 1 || !strings.Contains(s, "--src") {
		t.Errorf("exit %d:\n%s", code, s)
	}
}

// Two broken properties in one cfg must both be reported in a single check.
func TestAllFailingPropertiesListed(t *testing.T) {
	code, s := analyzeCheck(t, func(s string) string {
		s = strings.Replace(s, "Choose installation mode", "Pick a mode", 1)
		return strings.Replace(s, "Installing Harvester", "Installing", 1)
	})
	for _, want := range []string{"2 properties failed", "[FAIL 1/2] TitleKept", "[FAIL 2/2] ContentKept"} {
		if code != 2 || !strings.Contains(s, want) {
			t.Errorf("exit %d, missing %q:\n%s", code, want, s)
		}
	}
}
