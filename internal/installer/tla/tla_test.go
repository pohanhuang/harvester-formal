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
	"github.com/harvester/harvester-formal/internal/installer/tlc"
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

func TestRendersStateUpdatesAndVisiblePanels(t *testing.T) {
	f := &model.Flow{
		Vars: []model.Var{
			{Name: "config_Install_Mode", Kind: "enum", Domain: []string{"ModeCreate", "ModeInstall", "ModeJoin", "OTHER"}, Fixed: true},
			{Name: "config_Install_Role", Kind: "enum", Domain: []string{"RoleDefault", "OTHER"}, Fixed: true},
			{Name: "installModeOnly", Kind: "bool", Fixed: true},
			{Name: "selected", Kind: "enum", Domain: []string{"ModeCreate", "ModeInstall", "ModeJoin", "OTHER"}},
		},
		Init: []model.Init{{Panel: "askCreatePanel", Cond: &model.Cond{Op: "true"}}},
		Edges: []model.Edge{{
			ID: 1, From: "askCreatePanel", Trigger: "Enter", To: []string{"askRolePanel"},
			Cond: &model.Cond{Op: "var", Var: "config_Install_Mode", Val: "ModeJoin"},
			Updates: []model.Update{
				{Var: "config_Install_Mode", Val: "selected"},
				{Var: "installModeOnly", Val: "FALSE"},
				{Var: "installModeOnly", Val: "TRUE", Cond: &model.Cond{Op: "var", Var: "selected", Val: "ModeInstall"}},
				{Var: "config_Install_Role", Val: "RoleDefault", Cond: &model.Cond{Op: "var", Var: "selected", Val: "ModeInstall"}},
				{Var: "config_Install_Role", Val: "RoleDefault", Cond: &model.Cond{Op: "var", Var: "selected", Val: "ModeCreate"}},
			},
			Show: []string{"askRolePanel"}, Close: []string{"askCreatePanel"},
		}},
	}
	out, err := Render(f, "installer")
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		"VARIABLES panel, visiblePanels, config_Install_Mode, config_Install_Role, installModeOnly",
		"stateVars == <<visiblePanels, config_Install_Mode, config_Install_Role, installModeOnly>>",
		`/\ \E selected \in`,
		`config_Install_Mode' = (IF selected \in {"ModeCreate", "ModeInstall", "ModeJoin", "OTHER"} THEN selected ELSE "OTHER")`,
		`installModeOnly' = (IF selected = "ModeInstall" THEN TRUE ELSE FALSE)`,
		`config_Install_Role' = (IF selected = "ModeCreate" THEN "RoleDefault" ELSE (IF selected = "ModeInstall" THEN "RoleDefault" ELSE config_Install_Role))`,
		`visiblePanels' = (visiblePanels \cup {"askRolePanel"}) \ {"askCreatePanel"}`,
		"UNCHANGED <<>>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	if strings.Contains(strings.Split(s, "\n")[3], "selected") {
		t.Errorf("input selected must not be a TLA+ state variable:\n%s", s)
	}
	if _, err := os.Stat(jar()); err != nil {
		t.Skip("tla2tools.jar not found")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "installer.tla"), out, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("java", "-cp", jar(), "tla2sany.SANY", "installer.tla")
	cmd.Dir = dir
	if got, _ := cmd.CombinedOutput(); strings.Contains(strings.ToLower(string(got)), "error") {
		t.Fatalf("state-update TLA+ must parse:\n%s", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "Properties.tla"), []byte("---- MODULE Properties ----\nEXTENDS installer\nSpec == Init /\\ [][Next]_vars\n====\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "MC.cfg"), []byte("SPECIFICATION Spec\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := tlc.Run(dir, f, jar())
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind == "error" {
		t.Fatalf("state-update TLA+ must evaluate:\n%s", res.Report)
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
		`(TRUE /\ ~(v) /\ panel = "askCreatePanel" /\ visiblePanels = {"askCreatePanel"})`,
		`(v /\ panel = "installPanel" /\ visiblePanels = {"installPanel"})`,
		`Next == FALSE`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
