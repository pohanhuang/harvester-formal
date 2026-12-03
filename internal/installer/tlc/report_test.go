package tlc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

const witnessTrace = `Error: Invariant WitnessDiskPage is violated.
State 1: <Initial predicate>
/\ panel = "askRolePanel"
/\ config_Install_Role = "OTHER"
/\ visiblePanels = {"askRolePanel"}
/\ internal_noise = FALSE
State 2: <E_1 line 1 of module installer>
/\ panel = "diskPanel"
/\ config_Install_Role = "OTHER"
/\ visiblePanels = {"diskPanel"}
/\ internal_noise = TRUE
State 3: <E_999 line 2 of module installer>
/\ panel = "dataDiskPanel"
/\ config_Install_Role = "RoleWitness"
/\ visiblePanels = {"diskPanel",
                    "dataDiskPanel"}
/\ internal_noise = TRUE

42 states generated, 3 distinct states found
`

func reportFlow() *model.Flow {
	return &model.Flow{
		Vars:   []model.Var{{Name: "config_Install_Role", Go: "config.Install.Role", Kind: "enum", Fixed: true}, {Name: "internal_noise", Kind: "bool", Fixed: true}},
		Init:   []model.Init{{Panel: "askRolePanel", Pos: "console.go:1"}},
		Panels: []model.Panel{{Name: "dataDiskPanel", Pos: "console.go:30"}},
		Edges: []model.Edge{
			{ID: 1, From: "askRolePanel", Trigger: "Enter", To: []string{"diskPanel"}, Pos: "console.go:20", Updates: []model.Update{{Var: "config_Install_Role", Val: "selected"}}, Calls: []model.Call{{Func: "addRole.Enter handler", Pos: "console.go:10"}, {Func: "showDiskPage", Pos: "console.go:15"}, {Func: "showNext", Pos: "console.go:20"}}},
			{ID: 2, From: "dataDiskPanel", Trigger: "Enter", To: []string{"askRolePanel"}, Pos: "console.go:40", Cond: &model.Cond{Op: "not", Args: []*model.Cond{{Op: "var", Var: "internal_noise"}}}},
		},
	}
}

func TestReadableReport(t *testing.T) {
	opts := Options{SourceDir: "/source/console", Properties: map[string]Property{"WitnessDiskPage": {
		Expectation: "Witness disk pages contain only diskPanel.",
		Why:         "The visible disk-page panels do not match the Witness-only set.",
		Focus:       []string{"panel", "config_Install_Role", "visiblePanels"},
	}}}
	r := Explain(witnessTrace, reportFlow(), opts)
	wantAll(t, r, "TLC: invariant WitnessDiskPage", "Expected", opts.Properties["WitnessDiskPage"].Expectation,
		"Why it failed", opts.Properties["WitnessDiskPage"].Why, "Violation state", `config_Install_Role = "RoleWitness"`,
		`visiblePanels = {"diskPanel", "dataDiskPanel"}`, "Counterexample path", "addRole.Enter handler @ /source/console/console.go:10",
		"showDiskPage @ /source/console/console.go:15", "showNext @ /source/console/console.go:20",
		"call chain unavailable", "Related outgoing transitions (static; not executed counterexample steps)",
		"Model notes", "not a runtime stack")
	if strings.Contains(r.Report, "internal_noise =") || strings.Contains(r.Report, "42 states generated") {
		t.Errorf("default report leaked raw atoms/logs:\n%s", r.Report)
	}
	if strings.Count(r.Report, `config_Install_Role: "OTHER" -> "RoleWitness"`) != 1 {
		t.Errorf("must report the actual change exactly once:\n%s", r.Report)
	}
	step2 := strings.Split(strings.Split(r.Report, "step 2:")[1], "step 3:")[0]
	if strings.Contains(step2, "config_Install_Role:") {
		t.Errorf("unchanged role must not be reported as a change:\n%s", step2)
	}
	if strings.Contains(r.Report, "42 states") {
		t.Error("multiline value parser consumed TLC statistics")
	}
}

func TestReportMultipleInitialAssignments(t *testing.T) {
	f := reportFlow()
	f.Init = append(f.Init, model.Init{Panel: "askRolePanel", Pos: "console.go:99"})
	r := Explain(witnessTrace, f, Options{SourceDir: "/source/console"})
	wantAll(t, r, "/source/console/console.go:1 | /source/console/console.go:99 (candidate assignments)")
}

func TestReportFallbackAndVerbose(t *testing.T) {
	r := Explain(witnessTrace, reportFlow())
	wantAll(t, r, "Expected", "WitnessDiskPage must hold", "Why it failed", "evaluated to FALSE", "Counterexample path")
	verbose := Explain(witnessTrace, reportFlow(), Options{Verbose: true})
	wantAll(t, verbose, "Raw TLC output", witnessTrace)
}

func TestReportInitialViolationAndLoop(t *testing.T) {
	initial := `Error: Invariant WitnessDiskPage is violated by the initial state:
/\ panel = "dataDiskPanel"
/\ config_Install_Role = "RoleWitness"
/\ visiblePanels = {"diskPanel", "dataDiskPanel"}
`
	r := Explain(initial, reportFlow())
	if r.Kind != "invariant WitnessDiskPage" {
		t.Fatalf("initial violation classified as %q", r.Kind)
	}
	wantAll(t, r, "Violation state", `panel = "dataDiskPanel"`, "step 1: start at dataDiskPanel")
	loop := Explain(strings.Replace(witnessTrace, "Error: Invariant WitnessDiskPage is violated.", "Error: Temporal properties were violated.", 1)+"Back to state 2: <E_2>\n", reportFlow())
	wantAll(t, loop, "loops back to step 2", "Why it failed")
	stutter := Explain("Error: Temporal properties were violated.\nState 1: <Initial predicate>\n/\\ panel = \"diskPanel\"\nState 2: Stuttering\n", reportFlow())
	wantAll(t, stutter, "stutters forever at diskPanel")
}

func TestReportMetadataLoading(t *testing.T) {
	for _, tc := range []struct {
		name, metadata string
		invalid        bool
	}{
		{name: "missing"},
		{name: "valid", metadata: `{"WitnessDiskPage":{"expectation":"Only the installation disk is visible.","why":"Extra disk panels are visible.","focus":["visiblePanels"]}}`},
		{name: "malformed", metadata: "{", invalid: true},
		{name: "wrong type", metadata: `{"WitnessDiskPage":{"expectation":17}}`, invalid: true},
		{name: "unknown field", metadata: `{"WitnessDiskPage":{"expectation":"x","typo":true}}`, invalid: true},
		{name: "empty expectation", metadata: `{"WitnessDiskPage":{"why":"x"}}`, invalid: true},
		{name: "trailing JSON", metadata: `{} {}`, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.metadata != "" {
				if err := os.WriteFile(filepath.Join(dir, "explain.json"), []byte(tc.metadata), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			properties, err := loadProperties(dir)
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "explain.json")) {
					t.Fatalf("err = %v, want metadata error with filename", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.metadata != "" && properties["WitnessDiskPage"].Expectation != "Only the installation disk is visible." {
				t.Errorf("properties = %+v", properties)
			}
		})
	}
}
