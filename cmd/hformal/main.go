// hformal: Go TUI source → TLA+ → TLC.
//
//	hformal analyze <pkg-dir> --entry layoutInstall --nav showNext [--fixed a,b] -o specs/installer
//	hformal check specs/installer
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/harvester/harvester-formal/pkg/analyzer"
	"github.com/harvester/harvester-formal/pkg/model"
	"github.com/harvester/harvester-formal/pkg/tla"
	"github.com/harvester/harvester-formal/pkg/tlc"
)

const usage = `usage:
  hformal analyze <pkg-dir> --entry <func> --nav <func> [--fixed a,b] -o <spec-dir>
  hformal check <spec-dir>`

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run returns 0 ok, 1 usage/tool error or missed nav sites, 2 TLC violation.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 1
	}
	switch args[0] {
	case "analyze":
		return analyze(args[1:], stdout, stderr)
	case "check":
		return check(args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, usage)
	return 1
}

// splitPositional lets the positional dir appear before or after the flags.
func splitPositional(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func analyze(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	fs.SetOutput(stderr)
	entry := fs.String("entry", "layoutInstall", "entry func; its initPanel assignments are Init")
	nav := fs.String("nav", "showNext", "navigation func; its last panel arg gets focus")
	fixed := fs.String("fixed", "", "comma-separated idents whose atoms are fixed in Init")
	out := fs.String("o", "", "spec output dir")
	dir, rest := splitPositional(args)
	if err := fs.Parse(rest); err != nil {
		return 1
	}
	if dir == "" {
		dir = fs.Arg(0)
	}
	if dir == "" || *out == "" {
		fmt.Fprintln(stderr, usage)
		return 1
	}
	o := analyzer.Options{Entry: *entry, Nav: *nav}
	if *fixed != "" {
		o.Fixed = strings.Split(*fixed, ",")
	}
	f, err := analyzer.Analyze(dir, o)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	src, err := tla.Render(f)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	js, _ := json.MarshalIndent(f, "", "  ")
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	for name, b := range map[string][]byte{"flow.json": append(js, '\n'), "Transitions.tla": src} {
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	fixedN := 0
	for _, v := range f.Vars {
		if v.Fixed {
			fixedN++
		}
	}
	fmt.Fprintf(stdout, "panels=%d edges=%d vars=%d (fixed %d) init=%d\n", len(f.Panels), len(f.Edges), len(f.Vars), fixedN, len(f.Init))
	fmt.Fprintf(stdout, "%s call sites reached: %d/%d\n", *nav, f.Coverage.Reached, f.Coverage.Total)
	for _, m := range f.Coverage.Missed {
		fmt.Fprintf(stdout, "  NOT REACHED: %s\n", m)
	}
	if len(f.Coverage.Missed) > 0 {
		return 1
	}
	return 0
}

func check(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, usage)
		return 1
	}
	dir := args[0]
	b, err := os.ReadFile(filepath.Join(dir, "flow.json"))
	if err != nil {
		fmt.Fprintf(stderr, "%v (run hformal analyze first)\n", err)
		return 1
	}
	var f model.Flow
	if err := json.Unmarshal(b, &f); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	r, err := tlc.Run(dir, &f, tlc.DefaultJar())
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprint(stdout, r.Report)
	if !strings.HasSuffix(r.Report, "\n") {
		fmt.Fprintln(stdout)
	}
	switch {
	case r.OK:
		return 0
	case r.Kind == "error":
		return 1
	}
	return 2
}
