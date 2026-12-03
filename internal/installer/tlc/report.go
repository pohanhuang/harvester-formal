package tlc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

// Property describes the checked condition, not an inferred expected UI edge.
type Property struct {
	Expectation string   `json:"expectation"`
	Why         string   `json:"why,omitempty"`
	Focus       []string `json:"focus,omitempty"`
}

type Options struct {
	Verbose       bool
	SourceDir     string
	Properties    map[string]Property
	DownLikeEnter []string // panels whose Down must match Enter (hformal.json)
}

func reportOptions(options []Options) Options {
	if len(options) > 0 {
		return options[0]
	}
	return Options{}
}

func loadProperties(dir string) (map[string]Property, error) {
	path := filepath.Join(dir, "explain.json")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var properties map[string]Property
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&properties); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("%s: expected a single JSON object", path)
	}
	if properties == nil {
		return nil, fmt.Errorf("%s: expected a property object", path)
	}
	for name, property := range properties {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(property.Expectation) == "" {
			return nil, fmt.Errorf("%s: property %q requires a nonempty expectation", path, name)
		}
	}
	return properties, nil
}

type traceState struct {
	Number int
	Action string
	Values map[string]string
}

type trace struct {
	States []traceState
	Ending string
}

var (
	stateRe = regexp.MustCompile(`^State (\d+): (?:<(\w+)[ >]|(Stuttering))`)
	backRe  = regexp.MustCompile(`^Back to state (\d+)`)
	assign  = regexp.MustCompile(`^/\\ (\w+) = (.*)$`)
)

func parseTrace(out string) trace {
	var result trace
	var current *traceState
	pending := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasSuffix(line, "is violated by the initial state:") || strings.HasSuffix(line, "is equal to FALSE in the initial state:") {
			line = "State 1: <Initial predicate>"
		}
		if m := backRe.FindStringSubmatch(line); m != nil {
			result.Ending = "loops back to step " + m[1]
			break
		}
		if m := stateRe.FindStringSubmatch(line); m != nil {
			if m[3] != "" {
				panel := "unknown panel"
				if current != nil {
					panel = statePanel(*current)
				}
				result.Ending = "step " + m[1] + ": stutters forever at " + panel
				break
			}
			number, _ := strconv.Atoi(m[1])
			state := traceState{Number: number, Action: m[2], Values: map[string]string{}}
			if current != nil && current.Number == number && len(current.Values) == 0 {
				result.States[len(result.States)-1] = state
			} else {
				result.States = append(result.States, state)
			}
			current = &result.States[len(result.States)-1]
			pending = ""
			continue
		}
		if current == nil {
			continue
		}
		if m := assign.FindStringSubmatch(line); m != nil {
			pending = m[1]
			current.Values[pending] = m[2]
		} else if pending != "" && strings.TrimSpace(line) != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			current.Values[pending] += " " + strings.TrimSpace(line)
		} else {
			pending = ""
		}
	}
	return result
}

func statePanel(state traceState) string {
	if panel, err := strconv.Unquote(state.Values["panel"]); err == nil {
		return panel
	}
	return "unknown panel"
}

func sourcePos(pos, dir string) string {
	if pos == "" {
		return "source unavailable"
	}
	if dir != "" && !filepath.IsAbs(pos) {
		return filepath.Join(dir, pos)
	}
	return pos
}

func focusNames(property Property, f *model.Flow) []string {
	names := []string{"panel"}
	if len(property.Focus) > 0 {
		names = append(names, property.Focus...)
	} else {
		names = append(names, "visiblePanels")
		mutable := map[string]bool{}
		for _, edge := range f.Edges {
			for _, update := range edge.Updates {
				mutable[update.Var] = true
			}
		}
		for _, v := range f.Vars {
			if mutable[v.Name] || v.Fixed && v.Kind == "enum" {
				names = append(names, v.Name)
			}
		}
	}
	seen := map[string]bool{}
	var unique []string
	for _, name := range names {
		if !seen[name] {
			unique = append(unique, name)
			seen[name] = true
		}
	}
	return unique
}

func renderReport(kind string, tr trace, f *model.Flow, opts Options) string {
	name := strings.TrimPrefix(kind, "invariant ")
	property := opts.Properties[name]
	if property.Expectation == "" {
		property.Expectation = name + " must hold."
	}
	if property.Why == "" {
		property.Why = "The checked property evaluated to FALSE in the model evidence below."
		if kind == "deadlock" {
			property.Expectation = "A nonterminal state must have an enabled transition."
			property.Why = "No modeled transition is enabled in the final state."
		} else if kind == "liveness" {
			property.Expectation = "The checked temporal property must hold."
			property.Why = "The counterexample repeats or stutters without satisfying the temporal property."
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[FAIL] %s (TLC %s)\n\n[Expected]\n  %s\n\n[Why it failed]\n  %s\n", name, kind, property.Expectation, property.Why)
	if len(tr.States) == 0 {
		b.WriteString("\n[Path]\n  unavailable; use --verbose for the TLC output.\n")
		return b.String()
	}
	names := focusNames(property, f)
	final := tr.States[len(tr.States)-1]
	b.WriteString("\n[Violation]\n")
	width := 0
	for _, n := range names {
		if _, ok := final.Values[n]; ok && len(shortVar(n)) > width {
			width = len(shortVar(n))
		}
	}
	for _, n := range names {
		if value, ok := final.Values[n]; ok {
			fmt.Fprintf(&b, "  %-*s  %s\n", width, shortVar(n), strings.Trim(value, `"`+" "))
		}
	}
	edges := map[string]model.Edge{}
	for _, e := range f.Edges {
		edges[fmt.Sprintf("E_%d", e.ID)] = e
	}
	b.WriteString("\n[Path]")
	if !opts.Verbose && opts.SourceDir != "" {
		fmt.Fprintf(&b, "  src: %s", opts.SourceDir)
	}
	b.WriteString("\n")
	for i, state := range tr.States {
		panel := statePanel(state)
		if i == 0 {
			fmt.Fprintf(&b, "  %d. start at %s  %s\n", state.Number, panel, initPos(f, panel, opts.SourceDir))
			continue
		}
		previous := tr.States[i-1]
		if e, ok := edges[state.Action]; ok {
			fmt.Fprintf(&b, "  %d. %s -%s-> %s  %s", state.Number, statePanel(previous), e.Trigger, panel, sourcePos(e.Pos, opts.SourceDir))
			if opts.Verbose {
				fmt.Fprintf(&b, "  [%s]", state.Action)
			}
			b.WriteString("\n")
			renderCalls(&b, e, opts.SourceDir)
		} else {
			fmt.Fprintf(&b, "  %d. %s -> %s  [%s; call chain unavailable]\n", state.Number, statePanel(previous), panel, state.Action)
		}
		prefix := "       set  "
		for _, n := range names {
			old, had := previous.Values[n]
			if value, ok := state.Values[n]; ok && had && value != old && n != "panel" {
				fmt.Fprintf(&b, "%s%s: %s -> %s\n", prefix, shortVar(n), old, value)
				prefix = "            "
			}
		}
	}
	if tr.Ending != "" {
		fmt.Fprintf(&b, "  %s\n", tr.Ending)
	}
	if kind == "deadlock" {
		fmt.Fprintf(&b, "\n[Deadlock]\n  %s: no transition enabled (registered @ %s)\n", statePanel(final), sourcePos(panelPos(f, statePanel(final)), opts.SourceDir))
	}
	var outgoing []model.Edge
	for _, edge := range f.Edges {
		if edge.From == statePanel(final) {
			outgoing = append(outgoing, edge)
		}
	}
	if len(outgoing) > 0 {
		b.WriteString("\n[Related transitions]  (static; not executed counterexample steps)\n")
		for _, edge := range outgoing {
			fmt.Fprintf(&b, "  %s -%s-> %s  %s\n", edge.From, edge.Trigger, strings.Join(edge.To, "|"), sourcePos(edge.Pos, opts.SourceDir))
			fmt.Fprintf(&b, "       guard (symbolic): %s\n", guardText(edge.Cond, f))
			renderCalls(&b, edge, opts.SourceDir)
		}
	} else if kind == "deadlock" {
		b.WriteString("  no handler on this panel calls the nav func\n")
	}
	b.WriteString("\n[Notes]\n  OTHER is an abstract value, not a literal installer setting.\n  This is a model counterexample; source call chains are static, not a runtime stack.\n  Static outgoing transitions are investigation evidence, not proof of a unique root cause.\n  Use --verbose for all model atoms and raw TLC output.\n")
	out := b.String()
	if !opts.Verbose && opts.SourceDir != "" {
		out = strings.ReplaceAll(out, strings.TrimSuffix(opts.SourceDir, "/")+"/", "")
	}
	return out
}

func shortVar(n string) string { return strings.TrimPrefix(n, "config_Install_") }

func renderCalls(b *strings.Builder, edge model.Edge, dir string) {
	if len(edge.Calls) == 0 {
		b.WriteString("       via  call chain unavailable\n")
	} else {
		names := make([]string, len(edge.Calls))
		for i, call := range edge.Calls {
			names[i] = call.Func
		}
		fmt.Fprintf(b, "       via  %s  (%s)\n", strings.Join(names, " -> "), sourcePos(edge.Calls[len(edge.Calls)-1].Pos, dir))
	}
	if edge.Dynamic {
		b.WriteString("       dynamic target: over-approximated, not a uniquely resolved runtime call\n")
	}
}

func guardText(c *model.Cond, f *model.Flow) string {
	if c == nil || c.Op == "true" {
		return "TRUE"
	}
	if c.Op == "var" {
		name := c.Var
		if v := f.VarByName(c.Var); v != nil && v.Go != "" {
			name = v.Go
		}
		if c.Val != "" {
			return fmt.Sprintf("%s == %q", name, c.Val)
		}
		return name
	}
	if c.Op == "not" {
		return "!(" + guardText(c.Args[0], f) + ")"
	}
	var parts []string
	for _, arg := range c.Args {
		parts = append(parts, guardText(arg, f))
	}
	separator := " && "
	if c.Op == "or" {
		separator = " || "
	}
	return "(" + strings.Join(parts, separator) + ")"
}

func initPos(f *model.Flow, panel, dir string) string {
	var positions []string
	for _, in := range f.Init {
		if in.Panel == panel {
			positions = append(positions, sourcePos(in.Pos, dir))
		}
	}
	if len(positions) == 0 {
		return sourcePos("", dir)
	}
	result := strings.Join(positions, " | ")
	if len(positions) > 1 {
		result += " (candidate assignments)"
	}
	return result
}

func panelPos(f *model.Flow, panel string) string {
	for _, p := range f.Panels {
		if p.Name == panel {
			return p.Pos
		}
	}
	return ""
}
