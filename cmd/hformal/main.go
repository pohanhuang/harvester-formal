// hformal: Go TUI source → TLA+ → TLC.
//
//	hformal analyze <spec-dir> [--src <source-root>]   # hformal.json → flow.json + <dir>.tla
//	hformal check   <spec-dir> [--src <source-root>] [--verbose]   # analyze, then run TLC
//
// <spec-dir>/hformal.json: {"dir", "entry", "nav", "fixed"}; dir is relative
// to --src (default $HFORMAL_SRC, else the current directory).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/harvester/harvester-formal/internal/installer/analyzer"
	"github.com/harvester/harvester-formal/internal/installer/model"
	"github.com/harvester/harvester-formal/internal/installer/tla"
	"github.com/harvester/harvester-formal/internal/installer/tlc"
	"github.com/harvester/harvester-formal/specs"
)

const usage = `usage:
  hformal analyze <spec-dir> [--src <source-root>]
  hformal check   <spec-dir> [--src <source-root>] [--verbose]`

type config struct {
	Dir   string   `json:"dir"`
	Entry string   `json:"entry"`
	Nav   string   `json:"nav"`
	Fixed []string `json:"fixed"`
	// Panels where Down must lead where Enter does; checked statically on flow.json.
	DownLikeEnter []string `json:"downLikeEnter"`
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run returns 0 ok, 1 usage/tool error or missed nav sites, 2 TLC violation.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "analyze" && args[0] != "check") {
		fmt.Fprintln(stderr, usage)
		return 1
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	srcDefault := os.Getenv("HFORMAL_SRC")
	if srcDefault == "" {
		srcDefault = "."
	}
	src := fs.String("src", srcDefault, "source root that hformal.json's dir is relative to (env HFORMAL_SRC)")
	verbose := fs.Bool("verbose", false, "include raw TLC output and all model atoms on failure")
	spec, rest := splitPositional(args[1:])
	if err := fs.Parse(rest); err != nil {
		return 1
	}
	if spec == "" {
		spec = fs.Arg(0)
	}
	if spec == "" {
		fmt.Fprintln(stderr, usage)
		return 1
	}
	if st, err := os.Stat(spec); err != nil || !st.IsDir() {
		if spec, err = extractBuiltin(spec); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer os.RemoveAll(filepath.Dir(spec))
	}
	f, code := analyze(spec, *src, stdout, stderr)
	if code != 0 || args[0] == "analyze" {
		return code
	}
	return check(spec, *src, f, *verbose, stdout, stderr)
}

// extractBuiltin copies the embedded specs/<name> into a temp dir, so
// `hformal check installer` works from a bare `go install`.
func extractBuiltin(name string) (string, error) {
	files, err := specs.FS.ReadDir(name)
	if err != nil {
		return "", fmt.Errorf("%s: not a directory and not a built-in component", name)
	}
	// the generated <name>.tla takes the dir name, so keep the component name.
	root, err := os.MkdirTemp("", "hformal-")
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	for _, f := range files {
		b, _ := specs.FS.ReadFile(name + "/" + f.Name())
		if err := os.WriteFile(filepath.Join(dir, f.Name()), b, 0o644); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// splitPositional lets the positional dir appear before or after the flags.
func splitPositional(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func loadConfig(spec string) (*config, error) {
	p := filepath.Join(spec, "hformal.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var c config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %v", p, err)
	}
	if c.Dir == "" || c.Entry == "" || c.Nav == "" {
		return nil, fmt.Errorf("%s: dir, entry and nav are required", p)
	}
	return &c, nil
}

func analyze(spec, src string, stdout, stderr io.Writer) (*model.Flow, int) {
	c, err := loadConfig(spec)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, 1
	}
	dir := c.Dir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(src, dir)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		fmt.Fprintf(stderr, "source dir %s not found (set --src or HFORMAL_SRC to the source root)\n", dir)
		return nil, 1
	}
	f, err := analyzer.Analyze(dir, analyzer.Options{Entry: c.Entry, Nav: c.Nav, Fixed: c.Fixed})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, 1
	}
	out, err := tla.Render(f, filepath.Base(filepath.Clean(spec)))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return nil, 1
	}
	js, _ := json.MarshalIndent(f, "", "  ")
	for name, b := range map[string][]byte{"flow.json": append(js, '\n'), filepath.Base(filepath.Clean(spec)) + ".tla": out} {
		if err := os.WriteFile(filepath.Join(spec, name), b, 0o644); err != nil {
			fmt.Fprintln(stderr, err)
			return nil, 1
		}
	}
	fixedN := 0
	for _, v := range f.Vars {
		if v.Fixed {
			fixedN++
		}
	}
	fmt.Fprintf(stdout, "source: %s\n", dir)
	fmt.Fprintf(stdout, "panels=%d edges=%d vars=%d (fixed %d) init=%d\n", len(f.Panels), len(f.Edges), len(f.Vars), fixedN, len(f.Init))
	fmt.Fprintf(stdout, "%s call sites reached: %d/%d\n", c.Nav, f.Coverage.Reached, f.Coverage.Total)
	for _, m := range f.Coverage.Missed {
		fmt.Fprintf(stdout, "  NOT REACHED: %s\n", m)
	}
	if len(f.Coverage.Missed) > 0 {
		return nil, 1
	}
	return f, 0
}

func check(spec, src string, f *model.Flow, verbose bool, stdout, stderr io.Writer) int {
	c, err := loadConfig(spec)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	dir := c.Dir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(src, dir)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	r, err := tlc.Run(spec, f, tlc.DefaultJar(), tlc.Options{Verbose: verbose, SourceDir: dir, DownLikeEnter: c.DownLikeEnter})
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
