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
		"Mode  ", "OTHER",
		"askCreatePanel -Enter-> clusterNetworkPanel  console.go:38",
		"passwordPanel -Enter-> diskPanel  console.go:83",
		"diskPanel: no transition enabled",
		"registered @ console.go:108",
		"diskPanel -Enter-> installPanel  console.go:104", // the edge that should have fired
	)
}

func TestExplainInvariant(t *testing.T) {
	r := explain(t, "invariant.out")
	if r.Kind != "invariant JoinNeverCreateOnly" {
		t.Fatalf("got %+v", r)
	}
	wantAll(t, r, "ModeJoin", "askRolePanel -Enter-> clusterNetworkPanel  console.go:49")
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

func TestDropInvariant(t *testing.T) {
	cfg := "SPECIFICATION Spec\nINVARIANTS A B\nINVARIANT C\n"
	if got := dropInvariant(cfg, "B"); got != "SPECIFICATION Spec\nINVARIANTS A\nINVARIANT C\n" {
		t.Errorf("drop B: %q", got)
	}
	if got := dropInvariant(cfg, "C"); got != "SPECIFICATION Spec\nINVARIANTS A B\n" {
		t.Errorf("drop C: %q", got)
	}
	if got := dropInvariant(cfg, "Z"); got != cfg {
		t.Errorf("drop absent: %q", got)
	}
}

func TestMerge(t *testing.T) {
	if r := merge(nil); !r.OK {
		t.Error("no failures must be OK")
	}
	r := merge([]*Result{{Kind: "invariant A", Report: "[FAIL] A (TLC invariant A)\n"}, {Kind: "error", Report: "TLC failed:\nboom"}})
	if r.OK || r.Kind != "error" {
		t.Errorf("%+v", r)
	}
	for _, want := range []string{"2 properties failed:\n  [FAIL 1/2] A\n  [FAIL 2/2] error", "[FAIL 1/2] A (TLC invariant A)", "[FAIL 2/2] error\nTLC failed:"} {
		if !strings.Contains(r.Report, want) {
			t.Errorf("missing %q:\n%s", want, r.Report)
		}
	}
	if !strings.HasSuffix(r.Report, "[FAIL 2/2] error") {
		t.Errorf("summary must also end the report:\n%s", r.Report)
	}
	if r := merge([]*Result{{Kind: "invariant A", Report: "[FAIL] A\n"}}); r.Report != "[FAIL] A" {
		t.Errorf("single failure unchanged: %q", r.Report)
	}
}

func TestDownLikeEnter(t *testing.T) {
	f := &model.Flow{
		Panels: []model.Panel{{Name: "a"}, {Name: "b"}},
		Edges: []model.Edge{
			{From: "a", Trigger: "Enter", To: []string{"b"}, Calls: []model.Call{{Pos: "x.go:1"}}},
			{From: "a", Trigger: "Down", To: []string{"b"}},
			{From: "b", Trigger: "Enter", To: []string{"a"}},
		},
	}
	if r := downLikeEnter(f, []string{"a"}); r != nil {
		t.Errorf("a matches: %s", r.Report)
	}
	r := downLikeEnter(f, []string{"a", "b"})
	if r == nil || !strings.Contains(r.Report, "b\n    Enter -> a") || !strings.Contains(r.Report, "Down  -> (no binding)") {
		t.Errorf("b must fail: %+v", r)
	}
	if r := downLikeEnter(f, []string{"zz"}); r == nil || r.Kind != "error" {
		t.Errorf("unknown panel must be a tool error: %+v", r)
	}
}
