package tlc

import (
	"os"
	"strings"
	"testing"

	"github.com/harvester/harvester-formal/internal/installer/analyzer"
	"github.com/harvester/harvester-formal/internal/installer/model"
)

func fixtureFlow(t *testing.T) *model.Flow {
	t.Helper()
	f, err := analyzer.Analyze("../analyzer/testdata/fixture", analyzer.Options{Entry: "layoutInstall", Nav: "showNext", Fixed: []string{"alreadyInstalled"}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func explain(t *testing.T, file string) *Result {
	t.Helper()
	out, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return Explain(string(out), fixtureFlow(t))
}

func wantAll(t *testing.T, r *Result, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(r.Report, s) {
			t.Errorf("report missing %q:\n%s", s, r.Report)
		}
	}
}

func TestExplainOK(t *testing.T) {
	if r := explain(t, "ok.out"); !r.OK || r.Kind != "" {
		t.Errorf("got %+v", r)
	}
}

func TestExplainDeadlock(t *testing.T) {
	r := explain(t, "deadlock.out")
	if r.OK || r.Kind != "deadlock" {
		t.Fatalf("got %+v", r)
	}
	wantAll(t, r,
		"config_Install_Mode = \"OTHER\"",
		"askCreatePanel -Enter-> clusterNetworkPanel @ console.go:38",
		"passwordPanel -Enter-> diskPanel @ console.go:83",
		"deadlock at diskPanel",
		"registered @ console.go:108",
		"diskPanel -Enter-> installPanel @ console.go:104", // the edge that should have fired
	)
}

func TestExplainInvariant(t *testing.T) {
	r := explain(t, "invariant.out")
	if r.Kind != "invariant JoinNeverCreateOnly" {
		t.Fatalf("got %+v", r)
	}
	wantAll(t, r, `config_Install_Mode = "ModeJoin"`, "askRolePanel -Enter-> clusterNetworkPanel @ console.go:49")
}

func TestExplainLiveness(t *testing.T) {
	r := explain(t, "liveness.out")
	if r.Kind != "liveness" {
		t.Fatalf("got %+v", r)
	}
	wantAll(t, r, "stutters forever at diskPanel")
}

func TestMissingJar(t *testing.T) {
	_, err := Run(t.TempDir(), &model.Flow{}, "/nope.jar")
	if err == nil || !strings.Contains(err.Error(), "tla2tools.jar not found") {
		t.Errorf("err = %v", err)
	}
}
