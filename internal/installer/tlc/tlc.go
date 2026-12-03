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
	var r *Result
	for _, cfg := range []string{"MC.cfg", "Nav.cfg"} {
		if _, err := os.Stat(filepath.Join(dir, cfg)); cfg != "MC.cfg" && err != nil {
			continue
		}
		cmd := exec.Command("java", "-XX:+UseParallelGC", "-cp", jar, "tlc2.TLC",
			"-config", cfg, "-workers", "auto", "-metadir", filepath.Join(meta, cfg), "Properties")
		cmd.Dir = dir
		out, _ := cmd.CombinedOutput() // TLC's exit code encodes the violation; Explain reads the text.
		if r = Explain(string(out), f, opts); !r.OK {
			break
		}
	}
	return r, nil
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
