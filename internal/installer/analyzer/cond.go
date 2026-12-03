package analyzer

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/printer"
	"go/token"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

// registry turns Go condition leaves into TLA+ variables. Same normalized
// text → same variable.
type registry struct {
	fset    *token.FileSet
	consts  map[string]bool // package-level const names
	imports map[string]bool // imported package names
	fixed   map[string]bool // idents forced to config (fixed) atoms
	byKey   map[string]*model.Var
	domain  map[string]map[string]bool
	names   map[string]bool
}

func newRegistry(fset *token.FileSet, fixed []string) *registry {
	r := &registry{fset: fset, consts: map[string]bool{}, imports: map[string]bool{}, fixed: map[string]bool{},
		byKey: map[string]*model.Var{}, domain: map[string]map[string]bool{}, names: map[string]bool{}}
	for _, f := range fixed {
		r.fixed[f] = true
	}
	return r
}

var cfgPrefix = regexp.MustCompile(`(?:\w+\.)+config\.`)

// norm makes p.c.config.X, c.config.X and config.X the same text.
func norm(s string) string { return cfgPrefix.ReplaceAllString(s, "config.") }

func (r *registry) str(n ast.Node) string {
	var buf bytes.Buffer
	printer.Fprint(&buf, r.fset, n)
	return strings.Join(strings.Fields(buf.String()), " ")
}

func (r *registry) isConst(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return r.consts[e.Name]
	case *ast.SelectorExpr:
		id, ok := e.X.(*ast.Ident)
		return ok && r.imports[id.Name]
	}
	return false
}

// cond converts a Go boolean expression into a condition tree.
func (r *registry) cond(e ast.Expr) *model.Cond {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return r.cond(e.X)
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			return not(r.cond(e.X))
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND:
			return and(r.cond(e.X), r.cond(e.Y))
		case token.LOR:
			return or(r.cond(e.X), r.cond(e.Y))
		case token.EQL, token.NEQ:
			var c *model.Cond
			x, k := e.X, e.Y
			if r.isConst(x) && !r.isConst(k) {
				x, k = k, x
			}
			if r.isConst(k) && !r.isConst(x) {
				c = r.eq(x, k)
			} else { // x != y is not(x == y): one variable for both spellings
				c = r.boolVar(&ast.BinaryExpr{X: e.X, Op: token.EQL, Y: e.Y})
			}
			if e.Op == token.NEQ {
				return not(c)
			}
			return c
		}
	}
	return r.boolVar(e)
}

// eq is the atom `x == k` for a constant k: enum var x.
func (r *registry) eq(x, k ast.Expr) *model.Cond {
	text := norm(r.str(x))
	v := r.get("enum", text, r.isFixed(x, text))
	val := strings.TrimPrefix(norm(r.str(k)), "config.")
	r.domain[v.Name][val] = true
	return &model.Cond{Op: "var", Var: v.Name, Val: val}
}

// caseCond is `tag == v` for a tagged switch, or v itself for `switch {`.
func (r *registry) caseCond(tag, v ast.Expr) *model.Cond {
	if tag == nil {
		return r.cond(v)
	}
	return r.cond(&ast.BinaryExpr{X: tag, Op: token.EQL, Y: v})
}

func (r *registry) boolVar(e ast.Expr) *model.Cond {
	text := norm(r.str(e))
	return &model.Cond{Op: "var", Var: r.get("bool", text, r.isFixed(e, text)).Name}
}

func (r *registry) isFixed(e ast.Expr, text string) bool {
	if strings.Contains(text, "config.") {
		return true
	}
	fixed := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && r.fixed[id.Name] {
			fixed = true
		}
		return !fixed
	})
	return fixed
}

func (r *registry) get(kind, text string, fixed bool) *model.Var {
	key := kind + "|" + text
	if v, ok := r.byKey[key]; ok {
		return v
	}
	name := tlaName(text)
	for i := 2; r.names[name] || reserved[name]; i++ {
		name = tlaName(text) + "_" + strconv.Itoa(i)
	}
	r.names[name] = true
	v := &model.Var{Name: name, Go: text, Kind: kind, Fixed: fixed}
	r.byKey[key] = v
	r.domain[name] = map[string]bool{}
	return v
}

// vars returns the vars referenced by used, sorted by name, domains finalized.
func (r *registry) varByName(name string) *model.Var {
	for _, v := range r.byKey {
		if v.Name == name {
			return v
		}
	}
	return nil
}

func (r *registry) vars(used map[string]bool) []model.Var {
	var out []model.Var
	for _, v := range r.byKey {
		if !used[v.Name] {
			continue
		}
		c := *v
		if c.Kind == "enum" {
			for d := range r.domain[c.Name] {
				c.Domain = append(c.Domain, d)
			}
			sort.Strings(c.Domain)
			c.Domain = append(c.Domain, "OTHER")
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var reserved = map[string]bool{
	"panel": true, "vars": true, "cfgVars": true, "Init": true, "Next": true, "Panels": true,
	"CfgTypeOK": true, "Fairness": true, "Spec": true, "Done": true, "Terminal": true,
	"TypeInvariant": true, "OTHER": true, "TRUE": true, "FALSE": true, "BOOLEAN": true,
}

var (
	opWords  = strings.NewReplacer("==", "_eq_", "!=", "_ne_", ">=", "_ge_", "<=", "_le_", ">", "_gt_", "<", "_lt_", "!", "not_", `""`, "empty")
	nonIdent = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

func tlaName(s string) string {
	s = strings.Trim(nonIdent.ReplaceAllString(opWords.Replace(s), "_"), "_")
	if s == "" || (s[0] >= '0' && s[0] <= '9') {
		s = "v_" + s
	}
	return s
}

// --- condition tree constructors ---

var condTrue = &model.Cond{Op: "true"}

func and(cs ...*model.Cond) *model.Cond {
	var args []*model.Cond
	for _, c := range cs {
		parts := []*model.Cond{c}
		if c.Op == "and" {
			parts = c.Args
		}
		for _, p := range parts {
			if p.Op != "true" && !containsCond(args, p) {
				args = append(args, p)
			}
		}
	}
	switch len(args) {
	case 0:
		return condTrue
	case 1:
		return args[0]
	}
	return &model.Cond{Op: "and", Args: args}
}

func or(cs ...*model.Cond) *model.Cond {
	var args []*model.Cond
	for _, c := range cs {
		if c.Op == "true" {
			return condTrue
		}
		parts := []*model.Cond{c}
		if c.Op == "or" {
			parts = c.Args
		}
		for _, p := range parts {
			if !containsCond(args, p) {
				args = append(args, p)
			}
		}
	}
	if len(args) == 1 {
		return args[0]
	}
	return &model.Cond{Op: "or", Args: args}
}

func not(c *model.Cond) *model.Cond {
	if c.Op == "not" {
		return c.Args[0]
	}
	return &model.Cond{Op: "not", Args: []*model.Cond{c}}
}

func containsCond(list []*model.Cond, c *model.Cond) bool {
	for _, x := range list {
		if reflect.DeepEqual(x, c) {
			return true
		}
	}
	return false
}

func condKey(c *model.Cond) string {
	b, _ := json.Marshal(c)
	return string(b)
}

// usedVars adds every var referenced by c to m.
func usedVars(c *model.Cond, m map[string]bool) {
	if c == nil {
		return
	}
	if c.Op == "var" {
		m[c.Var] = true
	}
	for _, a := range c.Args {
		usedVars(a, m)
	}
}
