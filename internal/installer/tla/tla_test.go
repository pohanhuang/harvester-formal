package tla

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/harvester/harvester-formal/internal/installer/analyzer"
	"github.com/harvester/harvester-formal/internal/installer/model"
)

var update = flag.Bool("update", false, "rewrite golden files")

func fixtureFlow(t *testing.T) *model.Flow {
	t.Helper()
	f, err := analyzer.Analyze("../analyzer/testdata/fixture", analyzer.Options{Entry: "layoutInstall", Nav: "showNext", Fixed: []string{"alreadyInstalled"}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestGolden(t *testing.T) {
	got, err := Render(fixtureFlow(t), "installer")
	if err != nil {
		t.Fatal(err)
	}
	golden := "testdata/installer.golden.tla"
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(golden, got, 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("differs from %s (run with -update):\n%s", golden, got)
	}
}

func jar() string {
	if j := os.Getenv("TLA2TOOLS"); j != "" {
		return j
	}
	return filepath.Join(os.Getenv("HOME"), "hack-tla+/tla2tools.jar")
}

func TestSANY(t *testing.T) {
	if _, err := os.Stat(jar()); err != nil {
		t.Skip("tla2tools.jar not found")
	}
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("java not found")
	}
	out, err := Render(fixtureFlow(t), "installer")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "installer.tla"), out, 0o644)
	cmd := exec.Command("java", "-cp", jar(), "tla2sany.SANY", "installer.tla")
	cmd.Dir = dir
	res, _ := cmd.CombinedOutput()
	if s := strings.ToLower(string(res)); strings.Contains(s, "error") || !strings.Contains(s, "semantic processing") {
		t.Errorf("SANY:\n%s", res)
	}
}

func TestInitOverride(t *testing.T) {
	f := &model.Flow{
		Vars: []model.Var{{Name: "v", Go: "v", Kind: "bool", Fixed: true}},
		Init: []model.Init{
			{Panel: "askCreatePanel", Cond: &model.Cond{Op: "true"}},
			{Panel: "installPanel", Cond: &model.Cond{Op: "var", Var: "v"}},
		},
	}
	out, err := Render(f, "installer")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`(TRUE /\ ~(v) /\ panel = "askCreatePanel")`,
		`(v /\ panel = "installPanel")`,
		`Next == FALSE`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
