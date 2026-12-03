// Package tlc runs TLC on a spec directory and maps the counterexample back
// to Go source positions recorded in the flow.
package tlc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

type Result struct {
	OK     bool
	Kind   string // "", "deadlock", "invariant <Name>", "liveness", "error"
	Report string
}

// DefaultJar is $TLA2TOOLS, else ~/hack-tla+/tla2tools.jar.
func DefaultJar() string {
	if j := os.Getenv("TLA2TOOLS"); j != "" {
		return j
	}
	return filepath.Join(os.Getenv("HOME"), "hack-tla+/tla2tools.jar")
}

// Run model-checks dir/Properties.tla with dir/MC.cfg.
func Run(dir string, f *model.Flow, jar string) (*Result, error) {
	if _, err := os.Stat(jar); err != nil {
		return nil, fmt.Errorf("tla2tools.jar not found at %s (set TLA2TOOLS)", jar)
	}
	if _, err := exec.LookPath("java"); err != nil {
		return nil, fmt.Errorf("java not found in PATH")
	}
	meta, err := os.MkdirTemp("", "hformal-tlc-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(meta)
	cmd := exec.Command("java", "-XX:+UseParallelGC", "-cp", jar, "tlc2.TLC",
		"-config", "MC.cfg", "-workers", "auto", "-metadir", meta, "Properties")
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput() // TLC's exit code encodes the violation; Explain reads the text
	return Explain(string(out), f), nil
}

var (
	stateRe = regexp.MustCompile(`^State (\d+): (?:<(\w+)[ >]|(Stuttering))`)
	backRe  = regexp.MustCompile(`^Back to state (\d+)`)
	assign  = regexp.MustCompile(`^/\\ (\w+) = (.*)$`)
	invRe   = regexp.MustCompile(`(?:Invariant (\w+) is violated|invariant of (\w+) is equal to FALSE)`)
)

// Explain turns TLC output into a report with Go file:line per step.
func Explain(out string, f *model.Flow) *Result {
	r := &Result{}
	switch {
	case strings.Contains(out, "Deadlock reached"):
		r.Kind = "deadlock"
	case invRe.MatchString(out):
		m := invRe.FindStringSubmatch(out)
		r.Kind = "invariant " + m[1] + m[2] // exactly one group matches
	case strings.Contains(out, "Temporal properties were violated"):
		r.Kind = "liveness"
	case strings.Contains(out, "Error:") || !strings.Contains(out, "Model checking completed. No error has been found."):
		r.Kind = "error"
		r.Report = "TLC failed:\n" + out
		return r
	default:
		r.OK = true
		r.Report = "TLC: no error found"
		return r
	}

	edges := map[string]model.Edge{}
	for _, e := range f.Edges {
		edges[fmt.Sprintf("E_%d", e.ID)] = e
	}
	var b strings.Builder
	fmt.Fprintf(&b, "TLC: %s\n", r.Kind)
	step, action, prev, panel := 0, "", "", ""
	state, previous := map[string]string{}, map[string]string{}
	mutable := map[string]bool{}
	for _, e := range f.Edges {
		for _, u := range e.Updates {
			mutable[u.Var] = true
		}
	}
	flush := func() {
		if step == 0 {
			return
		}
		if step == 1 {
			b.WriteString("config:\n")
			for _, v := range f.Vars {
				if val, ok := state[v.Name]; ok {
					fmt.Fprintf(&b, "  %s = %s    (go: %s)\n", v.Name, val, v.Go)
				}
			}
			fmt.Fprintf(&b, "step 1: start at %s @ %s\n", panel, initPos(f, panel))
			return
		}
		e, ok := edges[action]
		if !ok {
			fmt.Fprintf(&b, "step %d: %s -> %s (%s)\n", step, prev, panel, action)
		} else {
			fmt.Fprintf(&b, "step %d: %s -%s-> %s @ %s  [%s]\n", step, e.From, e.Trigger, panel, e.Pos, action)
		}
		var changes []string
		for name := range mutable {
			if previous[name] != state[name] {
				changes = append(changes, name+" = "+state[name])
			}
		}
		if len(changes) > 0 {
			sort.Strings(changes)
			fmt.Fprintf(&b, "  state: %s\n", strings.Join(changes, ", "))
		}
		previous = map[string]string{}
		for name, value := range state {
			previous[name] = value
		}
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasSuffix(line, "is violated by the initial state:") {
			line = "State 1: <Initial predicate>"
		}
		if m := stateRe.FindStringSubmatch(line); m != nil {
			flush()
			prev = panel
			step, _ = strconv.Atoi(m[1])
			action = m[2]
			if m[3] != "" {
				fmt.Fprintf(&b, "step %d: stutters forever at %s\n", step, panel)
				step = 0
			}
			continue
		}
		if m := backRe.FindStringSubmatch(line); m != nil {
			flush()
			step = 0
			fmt.Fprintf(&b, "loops back to step %s\n", m[1])
			continue
		}
		if m := assign.FindStringSubmatch(line); m != nil && step > 0 {
			state[m[1]] = m[2]
			if m[1] == "panel" {
				panel, _ = strconv.Unquote(m[2])
			}
		}
	}
	flush()
	if r.Kind == "deadlock" {
		fmt.Fprintf(&b, "deadlock at %s: no transition enabled (registered @ %s)\n", panel, panelPos(f, panel))
		n := 0
		for _, e := range f.Edges {
			if e.From == panel {
				fmt.Fprintf(&b, "  guarded edge: %s -%s-> %s @ %s\n", e.From, e.Trigger, strings.Join(e.To, "|"), e.Pos)
				n++
			}
		}
		if n == 0 {
			b.WriteString("  no handler on this panel calls the nav func\n")
		}
	}
	r.Report = b.String()
	return r
}

func initPos(f *model.Flow, panel string) string {
	var ps []string
	for _, i := range f.Init {
		if i.Panel == panel {
			ps = append(ps, i.Pos)
		}
	}
	return strings.Join(ps, ", ")
}

func panelPos(f *model.Flow, panel string) string {
	for _, p := range f.Panels {
		if p.Name == panel {
			return p.Pos
		}
	}
	return "?"
}
