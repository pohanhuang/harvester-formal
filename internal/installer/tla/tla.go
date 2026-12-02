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
	ID                                        int
	Name, Comment, From, Guard, Quant, Target string
}

type group struct {
	From  string
	Terms []string
}

type view struct {
	Module, Vars, CfgVars, Panels, CfgTypeOK, InitQuant string
	Titles, Labels, Contents                            string
	InitCases                                           []string
	Actions                                             []action
	Groups                                              []group
}

// Render returns module.tla for f. Config (Fixed) vars are state
// variables chosen in Init; input vars are re-chosen per step with \E.
func Render(f *model.Flow, module string) ([]byte, error) {
	r := renderer{vars: map[string]model.Var{}}
	var cfg, types []string
	for _, v := range f.Vars {
		r.vars[v.Name] = v
		if v.Fixed {
			cfg = append(cfg, v.Name)
			types = append(types, v.Name+` \in `+domain(v))
		}
	}
	vw := view{
		Module:    module,
		Titles:    textMap(f.Titles),
		Labels:    textMap(f.Labels),
		Contents:  textMap(f.Contents),
		Vars:      strings.Join(append([]string{"panel"}, cfg...), ", "),
		CfgVars:   strings.Join(cfg, ", "),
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
		a := action{
			ID:      e.ID,
			Guard:   "TRUE",
			Name:    fmt.Sprintf("E_%d", e.ID),
			Comment: fmt.Sprintf("go: %s  %s -%s-> %s", e.Pos, e.From, e.Trigger, strings.Join(e.To, "|")),
			From:    e.From,
			Quant:   r.quant(e.Cond),
			Target:  "panel' = " + to[0],
		}
		if e.Cond.Op != "true" {
			a.Guard = r.cond(e.Cond)
		}
		if len(to) > 1 {
			a.Target = `panel' \in {` + strings.Join(to, ", ") + "}"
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

func (r renderer) cond(c *model.Cond) string {
	switch c.Op {
	case "true":
		return "TRUE"
	case "var":
		if c.Val != "" {
			return fmt.Sprintf("%s = %q", c.Var, c.Val)
		}
		return c.Var
	case "not":
		return "~(" + r.cond(c.Args[0]) + ")"
	}
	op := ` /\ `
	if c.Op == "or" {
		op = ` \/ `
	}
	var parts []string
	for _, a := range c.Args {
		parts = append(parts, r.cond(a))
	}
	return "(" + strings.Join(parts, op) + ")"
}

// quant is `\E x \in D, ... : ` over the input vars used by cs, or "".
func (r renderer) quant(cs ...*model.Cond) string {
	used := map[string]bool{}
	var walk func(*model.Cond)
	walk = func(c *model.Cond) {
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
