// Package tla renders a model.Flow as the TLA+ module installer.
package tla

import (
	"bytes"
	_ "embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"text/template"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

//go:embed installer.tmpl
var tmplText string

var tmpl = template.Must(template.New("t").Parse(tmplText))

type action struct {
	ID                         int
	Name, Comment, From, Guard string
	Body, Unchanged            string
}

type group struct {
	From  string
	Terms []string
}

type view struct {
	Module, Vars, NavVars, CfgVars, StateVars, Panels, CfgTypeOK, InitQuant string
	Titles, Labels, Contents                                                string
	InitCases                                                               []string
	Actions                                                                 []action
	Groups                                                                  []group
}

// Render returns module.tla for f. Config (Fixed) vars are state
// variables chosen in Init; input vars are re-chosen per step with \E.
func Render(f *model.Flow, module string) ([]byte, error) {
	r := renderer{vars: map[string]model.Var{}}
	mutable := map[string]bool{}
	for _, e := range f.Edges {
		for _, u := range e.Updates {
			mutable[u.Var] = true
		}
	}
	var cfg, state, fixed, types []string
	for _, v := range f.Vars {
		if v.Name == "panel" || v.Name == "visiblePanels" { // NavView soundness needs guards blind to visiblePanels
			return nil, fmt.Errorf("source atom %q collides with a model variable", v.Name)
		}
		r.vars[v.Name] = v
		if !v.Fixed {
			continue
		}
		fixed = append(fixed, v.Name)
		types = append(types, v.Name+` \in `+domain(v))
		if mutable[v.Name] {
			state = append(state, v.Name)
		} else {
			cfg = append(cfg, v.Name)
		}
	}
	vw := view{
		Module:    module,
		Titles:    textMap(f.Titles),
		Labels:    textMap(f.Labels),
		Contents:  textMap(f.Contents),
		Vars:      strings.Join(append([]string{"panel", "visiblePanels"}, fixed...), ", "),
		NavVars:   strings.Join(append([]string{"panel"}, fixed...), ", "),
		CfgVars:   strings.Join(cfg, ", "),
		StateVars: strings.Join(append([]string{"visiblePanels"}, state...), ", "),
		CfgTypeOK: "TRUE",
	}
	if len(types) > 0 {
		vw.CfgTypeOK = `/\ ` + strings.Join(types, "\n             /\\ ")
	}

	panels := map[string]bool{}
	var initConds []*model.Cond
	for i, in := range f.Init {
		panels[in.Panel] = true
		parts := []string{r.cond(in.Cond)}
		for _, later := range f.Init[i+1:] { // a later initPanel assignment overrides this one
			if later.Cond.Op != "true" {
				parts = append(parts, "~("+r.cond(later.Cond)+")")
			}
		}
		parts = append(parts, fmt.Sprintf("panel = %q", in.Panel))
		parts = append(parts, fmt.Sprintf("visiblePanels = {%q}", in.Panel))
		vw.InitCases = append(vw.InitCases, "("+strings.Join(parts, ` /\ `)+")")
		initConds = append(initConds, in.Cond)
	}
	vw.InitQuant = r.quant(initConds...)

	succ := map[string][]string{}
	for _, e := range f.Edges {
		panels[e.From] = true
		var to []string
		for _, t := range e.To {
			panels[t] = true
			to = append(to, fmt.Sprintf("%q", t))
		}
		target := "panel' = " + to[0]
		if len(to) > 1 {
			target = `panel' \in {` + strings.Join(to, ", ") + "}"
		}
		values := map[string]string{}
		for _, name := range state {
			values[name] = name
		}
		var conds []*model.Cond
		conds = append(conds, e.Cond)
		for _, u := range e.Updates {
			conds = append(conds, u.Cond)
			value := r.updateValue(u)
			if u.Cond != nil {
				value = "(IF " + r.condWithValues(u.Cond, values) + " THEN " + value + " ELSE " + values[u.Var] + ")"
			}
			values[u.Var] = value
		}
		guard := r.condWithValues(e.Cond, values)
		changes := []string{guard, target}
		for _, name := range state {
			if values[name] != name {
				changes = append(changes, name+"' = "+values[name])
			}
		}
		changes = append(changes, visibleUpdate(e.Show, e.Close))
		unchanged := append([]string{}, cfg...)
		for _, name := range state {
			if values[name] == name {
				unchanged = append(unchanged, name)
			}
		}
		inputs := make([]string, 0, len(e.Updates))
		for _, u := range e.Updates {
			inputs = append(inputs, u.Val)
		}
		quant := r.quantFor(conds, inputs)
		a := action{
			ID:        e.ID,
			Guard:     quant + guard,
			Name:      fmt.Sprintf("E_%d", e.ID),
			Comment:   fmt.Sprintf("go: %s  %s -%s-> %s", e.Pos, e.From, e.Trigger, strings.Join(e.To, "|")),
			From:      e.From,
			Body:      quant + "(" + strings.Join(changes, ` /\ `) + ")",
			Unchanged: strings.Join(unchanged, ", "),
		}
		vw.Actions = append(vw.Actions, a)
		succ[e.From] = append(succ[e.From], fmt.Sprintf("(IF G_%d THEN {%s} ELSE {})", e.ID, strings.Join(to, ", ")))
	}
	var froms []string
	for p := range succ {
		froms = append(froms, p)
	}
	sort.Strings(froms)
	for _, p := range froms {
		vw.Groups = append(vw.Groups, group{From: p, Terms: succ[p]})
	}
	var ps []string
	for p := range panels {
		ps = append(ps, fmt.Sprintf("%q", p))
	}
	sort.Strings(ps)
	vw.Panels = strings.Join(ps, ", ")

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vw); err != nil {
		return nil, err
	}
	return trailingWS.ReplaceAll(buf.Bytes(), nil), nil
}

var trailingWS = regexp.MustCompile(`(?m)[ \t]+$`)

type renderer struct{ vars map[string]model.Var }

func domain(v model.Var) string {
	if v.Kind != "enum" {
		return "BOOLEAN"
	}
	var q []string
	for _, d := range v.Domain {
		q = append(q, fmt.Sprintf("%q", d))
	}
	return "{" + strings.Join(q, ", ") + "}"
}

func (r renderer) cond(c *model.Cond) string { return r.condWithValues(c, nil) }

func (r renderer) condWithValues(c *model.Cond, values map[string]string) string {
	if c == nil || c.Op == "true" {
		return "TRUE"
	}
	switch c.Op {
	case "var":
		value := c.Var
		if values != nil && values[c.Var] != "" {
			value = values[c.Var]
		}
		if c.Val != "" {
			if strings.ContainsAny(value, " ()") {
				value = "(" + value + ")"
			}
			return fmt.Sprintf("%s = %q", value, c.Val)
		}
		return value
	case "not":
		return "~(" + r.condWithValues(c.Args[0], values) + ")"
	}
	op := ` /\ `
	if c.Op == "or" {
		op = ` \/ `
	}
	var parts []string
	for _, a := range c.Args {
		parts = append(parts, r.condWithValues(a, values))
	}
	return "(" + strings.Join(parts, op) + ")"
}

func (r renderer) updateValue(u model.Update) string {
	if u.Val == "TRUE" || u.Val == "FALSE" {
		return u.Val
	}
	if input := r.vars[u.Val]; input.Name != "" {
		if target := r.vars[u.Var]; !input.Fixed && target.Kind == "enum" {
			return "(IF " + u.Val + ` \in ` + domain(target) + " THEN " + u.Val + ` ELSE "OTHER")`
		}
		return u.Val
	}
	return fmt.Sprintf("%q", u.Val)
}

// quant is `\E x \in D, ... : ` over the input vars used by cs, or "".
func (r renderer) quant(cs ...*model.Cond) string { return r.quantFor(cs, nil) }

func (r renderer) quantFor(cs []*model.Cond, vals []string) string {
	used := map[string]bool{}
	var walk func(*model.Cond)
	walk = func(c *model.Cond) {
		if c == nil {
			return
		}
		if c.Op == "var" && !r.vars[c.Var].Fixed {
			used[c.Var] = true
		}
		for _, a := range c.Args {
			walk(a)
		}
	}
	for _, c := range cs {
		walk(c)
	}
	for _, value := range vals {
		if v := r.vars[value]; v.Name != "" && !v.Fixed {
			used[value] = true
		}
	}
	var names []string
	for n := range used {
		names = append(names, n)
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	var qs []string
	for _, n := range names {
		qs = append(qs, n+` \in `+domain(r.vars[n]))
	}
	return `\E ` + strings.Join(qs, ", ") + " : "
}

// visibleUpdate applies a navigation handler's Show and Close calls.
func visibleUpdate(show, close []string) string {
	if len(show) == 0 {
		show = []string{"panel'"}
	}
	set := func(panels []string) string {
		var values []string
		for _, panel := range panels {
			if panel == "panel'" {
				values = append(values, panel)
			} else {
				values = append(values, fmt.Sprintf("%q", panel))
			}
		}
		sort.Strings(values)
		return "{" + strings.Join(values, ", ") + "}"
	}
	return "visiblePanels' = (visiblePanels \\cup " + set(show) + ") \\ " + set(close)
}

// textMap renders panel -> strings as a TLA+ function panel -> set of strings.
func textMap(m map[string][]string) string {
	var ps, arms []string
	for p := range m {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	if len(ps) == 0 {
		return `[p \in {} |-> {}]`
	}
	var dom []string
	for _, p := range ps {
		var ss []string
		for _, s := range m[p] {
			ss = append(ss, fmt.Sprintf("%q", s))
		}
		dom = append(dom, fmt.Sprintf("%q", p))
		arms = append(arms, fmt.Sprintf("p = %q -> {%s}", p, strings.Join(ss, ", ")))
	}
	return `[p \in {` + strings.Join(dom, ", ") + `} |-> CASE ` + strings.Join(arms, "\n                    [] ") + `]`
}
