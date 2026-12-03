package analyzer

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

var update = flag.Bool("update", false, "rewrite golden files")

var fixtureOpts = Options{Entry: "layoutInstall", Nav: "showNext", Fixed: []string{"alreadyInstalled"}}

func TestFixtureGolden(t *testing.T) {
	f, err := Analyze("testdata/fixture", fixtureOpts)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.MarshalIndent(f, "", "  ")
	golden := "testdata/flow.golden.json"
	if *update {
		os.WriteFile(golden, got, 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("flow differs from %s (run with -update):\n%s", golden, got)
	}
}

func walkConds(f *model.Flow, fn func(*model.Cond)) {
	var rec func(*model.Cond)
	rec = func(c *model.Cond) {
		fn(c)
		for _, a := range c.Args {
			rec(a)
		}
	}
	for _, e := range f.Edges {
		rec(e.Cond)
	}
	for _, i := range f.Init {
		rec(i.Cond)
	}
}

func TestSwitchDefault(t *testing.T) {
	f, err := Analyze("testdata/fixture", fixtureOpts)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range f.Vars {
		if strings.Contains(v.Go, "default") {
			t.Errorf("var from switch default: %+v", v)
		}
	}
	// password Esc default branch = not(Mode == ModeJoin)
	found := false
	for _, e := range f.Edges {
		if e.From == "passwordPanel" && e.Trigger == "Esc" && e.To[0] == "clusterNetworkPanel" {
			found = e.Cond.Op == "not" && e.Cond.Args[0].Val == "ModeJoin"
		}
	}
	if !found {
		t.Errorf("password Esc default edge missing or wrong cond")
	}
}

func writePkg(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const miniHead = `package console
import "x/config"
const ( aPanel = "a"; bPanel = "b" )
func showNext(c *Console, names ...string) error { return nil }
func (c *Console) layoutInstall() error { initPanel := aPanel; _ = initPanel; return nil }
`

func TestAtomKindConflict(t *testing.T) {
	dir := writePkg(t, miniHead+`
func addA(c *Console) error {
	aV, err := widgets.NewSelect(c.Gui, aPanel, "", nil)
	aV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			if mode == config.ModeJoin { return showNext(c, bPanel) }
			if isOK(mode) { return showNext(c, bPanel) }
			return nil
		},
	}
	c.AddElement(aPanel, aV)
	return err
}`)
	f, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext"})
	if err != nil {
		t.Fatal(err)
	}
	var enum, boolean int
	for _, v := range f.Vars {
		switch {
		case v.Go == "mode" && v.Kind == "enum" && strings.Join(v.Domain, ",") == "ModeJoin,OTHER":
			enum++
		case v.Go == "isOK(mode)" && v.Kind == "bool":
			boolean++
		}
	}
	if enum != 1 || boolean != 1 {
		t.Errorf("vars = %+v", f.Vars)
	}
}

func TestNameCollision(t *testing.T) {
	dir := writePkg(t, miniHead+`
func addA(c *Console) error {
	aV, err := widgets.NewSelect(c.Gui, aPanel, "", nil)
	aV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			if a.b { return showNext(c, bPanel) }
			if a_b { return showNext(c, aPanel) }
			return nil
		},
	}
	c.AddElement(aPanel, aV)
	return err
}`)
	f, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext"})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, v := range f.Vars {
		names[v.Go] = v.Name
	}
	if names["a.b"] != "a_b" || names["a_b"] != "a_b_2" {
		t.Errorf("names = %v", names)
	}
}

func TestExtractsStateUpdatesAndPanelVisibility(t *testing.T) {
	// Removing assignment/Close/show extraction must fail this test: the edge
	// must carry the state changes and the complete visible-panel delta.
	dir := writePkg(t, miniHead+`
const ( cPanel = "c"; dPanel = "d" )
func addA(c *Console) error {
	aV, err := widgets.NewSelect(c.Gui, aPanel, "", nil)
	aV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			selected, _ := aV.GetData()
			c.config.Install.Mode = selected
			installModeOnly = false
			if selected == config.ModeInstall { installModeOnly = true }
			if selected == config.ModeUpgrade { }
			switch selected {
			case config.ModeCreate:
				c.config.Install.Role = config.RoleDefault
			}
			aV.Close()
			c.CloseElements(cPanel)
			if c.config.Install.Mode == config.ModeJoin { return showNext(c, bPanel) }
			return showNext(c, cPanel, dPanel)
		},
	}
	c.AddElement(aPanel, aV)
	return err
}
func addB(c *Console) error {
	bV, err := widgets.NewSelect(c.Gui, bPanel, "", nil)
	bV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			selected, _ := bV.GetData()
			c.config.Install.Role = selected
			return showNext(c, aPanel)
		},
	}
	c.AddElement(bPanel, bV)
	return err
}`)
	f, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext"})
	if err != nil {
		t.Fatal(err)
	}
	var join *model.Edge
	for i := range f.Edges {
		e := &f.Edges[i]
		if e.From == "aPanel" && e.Trigger == "Enter" && len(e.To) == 1 && e.To[0] == "bPanel" {
			join = e
		}
	}
	if join == nil {
		t.Fatal("missing aPanel Enter bPanel edge")
	}
	updates := map[string][]model.Update{}
	for _, u := range join.Updates {
		updates[u.Var] = append(updates[u.Var], u)
	}
	if got := updates["config_Install_Mode"]; len(got) != 1 || got[0].Val != "selected" {
		t.Errorf("Mode updates = %#v, want selected assignment", got)
	}
	if got := updates["config_Install_Role"]; len(got) != 1 || got[0].Val != "RoleDefault" || got[0].Cond == nil {
		t.Errorf("Role updates = %#v, want conditional RoleDefault", got)
	}
	if got := updates["installModeOnly"]; len(got) != 2 || got[0].Val != "FALSE" || got[1].Val != "TRUE" || got[1].Cond == nil {
		t.Errorf("installModeOnly updates = %#v, want FALSE then conditional TRUE", got)
	}
	for _, want := range []string{"bPanel"} {
		if !contains(join.Show, want) {
			t.Errorf("Show = %v, missing %s", join.Show, want)
		}
	}
	for _, want := range []string{"aPanel", "cPanel"} {
		if !contains(join.Close, want) {
			t.Errorf("Close = %v, missing %s", join.Close, want)
		}
	}
	mode := f.VarByName("config_Install_Mode")
	if mode == nil || !contains(mode.Domain, "ModeUpgrade") {
		t.Errorf("Mode domain = %#v, missing value assigned from selected", mode)
	}
	role := f.VarByName("config_Install_Role")
	if role == nil || contains(role.Domain, "ModeUpgrade") {
		t.Errorf("Role domain = %#v, must not inherit unrelated mode values", role)
	}
}

func TestDiskStatePanelsExcludeWitness(t *testing.T) {
	dir := writePkg(t, miniHead+`
func addA(c *Console) error {
	aV, err := widgets.NewSelect(c.Gui, aPanel, "", nil)
	aV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			if slices.Contains(state.panels, bPanel) { return showNext(c, bPanel) }
			return nil
		},
	}
	c.AddElement(aPanel, aV)
	return err
}`)
	f, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Edges) != 1 || !hasNotWitness(f.Edges[0].Cond) {
		t.Errorf("edge condition = %#v, want state.panels navigation to exclude Witness", f.Edges)
	}
}

func hasNotWitness(c *model.Cond) bool {
	if c == nil {
		return false
	}
	if c.Op == "not" && len(c.Args) == 1 && c.Args[0].Var == "config_Install_Role" && c.Args[0].Val == "RoleWitness" {
		return true
	}
	for _, arg := range c.Args {
		if hasNotWitness(arg) {
			return true
		}
	}
	return false
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

func TestUnresolved(t *testing.T) {
	dir := writePkg(t, miniHead+`
func addA(c *Console) error {
	aV, err := widgets.NewSelect(c.Gui, aPanel, "", nil)
	aV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error { return showNext(c, pick()) },
	}
	c.AddElement(aPanel, aV)
	return err
}`)
	_, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext"})
	if err == nil || !strings.Contains(err.Error(), "x.go:10") {
		t.Errorf("err = %v, want unresolved at x.go:10", err)
	}
}

// TestRealInstaller pins edges verified by reading the real source.
func TestRealInstaller(t *testing.T) {
	dir := os.Getenv("CONSOLE_DIR")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), "harvester/harvester/pkg/installer/console")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Skip("installer source not found; set CONSOLE_DIR")
	}
	f, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext", Fixed: []string{"alreadyInstalled"}})
	if err != nil {
		t.Fatal(err)
	}
	if f.Coverage.Reached != f.Coverage.Total || f.Coverage.Total == 0 {
		t.Errorf("coverage %d/%d missed=%v", f.Coverage.Reached, f.Coverage.Total, f.Coverage.Missed)
	}
	has := func(from, trig, to string) bool {
		for _, e := range f.Edges {
			if e.From == from && e.Trigger == trig {
				for _, x := range e.To {
					if x == to {
						return true
					}
				}
			}
		}
		return false
	}
	for _, w := range [][3]string{
		{"askCreatePanel", "Enter", "askRolePanel"},
		{"askCreatePanel", "Enter", "passwordPanel"},
		{"askInterfacePanel", "Enter", "askVlanIDPanel"},
		{"confirmInstallPanel", "Enter", "installPanel"},
		{"askNetworkTypePanel", "Enter", "askNetworkTypePanel"},
	} {
		if !has(w[0], w[1], w[2]) {
			t.Errorf("missing edge %v", w)
		}
	}
	mode := f.VarByName("config_Install_Mode")
	if mode == nil || !mode.Fixed || mode.Kind != "enum" ||
		!strings.Contains(strings.Join(mode.Domain, ","), "ModeCreate") ||
		!strings.Contains(strings.Join(mode.Domain, ","), "ModeJoin") {
		t.Errorf("mode var = %+v", mode)
	}
}
