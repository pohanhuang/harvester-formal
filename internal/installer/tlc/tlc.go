// Package tlc runs TLC and explains counterexamples using source provenance.
package tlc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

// Run model-checks dir/Properties.tla with dir/MC.cfg, then dir/Nav.cfg if present
// (properties blind to visiblePanels, checked under VIEW navVars), and optional explain.json.
// A violated invariant is dropped and the cfg re-run, so every failing property is listed.
func Run(dir string, f *model.Flow, jar string, options ...Options) (*Result, error) {
	if _, err := os.Stat(jar); err != nil {
		return nil, fmt.Errorf("tla2tools.jar not found at %s (set TLA2TOOLS)", jar)
	}
	if _, err := exec.LookPath("java"); err != nil {
		return nil, fmt.Errorf("java not found in PATH")
	}
	opts := reportOptions(options)
	properties, err := loadProperties(dir)
	if err != nil {
		return nil, err
	}
	if properties != nil {
		opts.Properties = properties
	}
	meta, err := os.MkdirTemp("", "hformal-tlc-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(meta)
	var fails []*Result
	if r := downLikeEnter(f, opts.DownLikeEnter); r != nil {
		fails = append(fails, r)
	}
	seen := map[string]bool{}
	runs := 0
	for _, cfg := range []string{"MC.cfg", "Nav.cfg"} {
		b, err := os.ReadFile(filepath.Join(dir, cfg))
		if err != nil {
			if cfg == "MC.cfg" {
				return nil, err
			}
			continue
		}
		text := string(b)
		for {
			runs++
			path := filepath.Join(meta, fmt.Sprintf("%d-%s", runs, cfg))
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				return nil, err
			}
			cmd := exec.Command("java", "-XX:+UseParallelGC", "-cp", jar, "tlc2.TLC",
				"-config", path, "-workers", "auto", "-metadir", path+".states", "Properties")
			cmd.Dir = dir
			out, _ := cmd.CombinedOutput() // TLC's exit code encodes the violation; Explain reads the text.
			r := Explain(string(out), f, opts)
			if r.OK {
				break
			}
			if !seen[r.Kind] { // both cfgs may report the same deadlock
				seen[r.Kind] = true
				fails = append(fails, r)
			}
			name, isInv := strings.CutPrefix(r.Kind, "invariant ")
			next := dropInvariant(text, name)
			if !isInv || next == text { // deadlock/error/liveness: dropping invariants cannot help
				break
			}
			text = next
		}
	}
	return merge(fails), nil
}

// dropInvariant removes name from single-line INVARIANT(S) entries of a TLC cfg.
// shortcut: names on continuation lines are not dropped, so later failures stay hidden; parse the cfg properly if specs start using them.
func dropInvariant(cfg, name string) string {
	var out []string
	for _, line := range strings.Split(cfg, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && (fields[0] == "INVARIANT" || fields[0] == "INVARIANTS") {
			kept := fields[:1:1]
			for _, n := range fields[1:] {
				if n != name {
					kept = append(kept, n)
				}
			}
			if len(kept) == 1 {
				continue
			}
			line = strings.Join(kept, " ")
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// merge lists every failure; a tool error wins the Kind so callers exit 1.
func merge(fails []*Result) *Result {
	if len(fails) == 0 {
		return &Result{OK: true, Report: "TLC: no error found"}
	}
	r := &Result{Kind: fails[0].Kind}
	var names, reports []string
	for i, x := range fails {
		if x.Kind == "error" {
			r.Kind = "error"
		}
		name := strings.TrimPrefix(strings.TrimPrefix(x.Kind, "invariant "), "static ")
		report := strings.TrimRight(x.Report, "\n")
		if len(fails) > 1 {
			tag := fmt.Sprintf("[FAIL %d/%d] ", i+1, len(fails))
			name = tag + name
			if rest, ok := strings.CutPrefix(report, "[FAIL] "); ok {
				report = tag + rest
			} else {
				report = name + "\n" + report
			}
		}
		names = append(names, name)
		reports = append(reports, report)
	}
	if len(fails) == 1 {
		r.Report = reports[0]
		return r
	}
	// Summary at both ends: CI logs are read from the bottom.
	summary := fmt.Sprintf("%d properties failed:\n  %s", len(fails), strings.Join(names, "\n  "))
	rule := "\n\n" + strings.Repeat("=", 72) + "\n"
	r.Report = summary + rule + strings.Join(reports, rule) + rule + summary
	return r
}

var invRe = regexp.MustCompile(`(?:Invariant (\w+) is violated|invariant of (\w+) is equal to FALSE)`)

// Explain renders model evidence, never a claim of a runtime stack or unique root cause.
func Explain(out string, f *model.Flow, options ...Options) *Result {
	r := &Result{}
	switch {
	case strings.Contains(out, "Deadlock reached"):
		r.Kind = "deadlock"
	case invRe.MatchString(out):
		m := invRe.FindStringSubmatch(out)
		r.Kind = "invariant " + m[1] + m[2]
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
	opts := reportOptions(options)
	r.Report = renderReport(r.Kind, parseTrace(out), f, opts)
	if opts.Verbose {
		r.Report += "\nRaw TLC output\n" + out
	}
	return r
}
