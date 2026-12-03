// Package analyzer extracts a TUI navigation flow from Go source with
// go/parser + go/ast. Ported from the tui-flow prototype: start at the entry
// func, follow handlers (KeyBindings/OnSelect/PostClose/PreShow), closures,
// factories and methods, and record every nav call with its enclosing
// if/switch conditions.
package analyzer

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

type Options struct {
	Entry string   // e.g. "layoutInstall": its assignments to initPanel give Init
	Nav   string   // e.g. "showNext": func(c, panels...) whose last panel gets focus
	Fixed []string // extra idents whose atoms are fixed in Init
}

type edge struct {
	from, trigger string
	cond          *model.Cond
	to            []string
	updates       []model.Update
	show          []string // all panel args to showNext (not just focus)
	closeP        []string // panels hidden in this handler
	dynamic       bool
	pos           token.Pos
	calls         []model.Call
}

type initCase struct {
	panel string
	cond  *model.Cond
	pos   token.Pos
}

type analyzer struct {
	o            Options
	fset         *token.FileSet
	reg          *registry
	panels       map[string]bool // package-level consts named *Panel
	panelPos     map[string]token.Pos
	funcs        map[string]*ast.FuncDecl
	methods      map[string]*ast.FuncDecl
	closures     map[*ast.FuncDecl]map[string][]*ast.FuncLit
	edges        []edge
	seen         map[string]bool
	inits        []initCase
	allNav       []token.Pos
	reached      map[token.Pos]bool
	strs         map[string]string                     // package-level string consts
	text         map[string]map[string]map[string]bool // kind -> panel -> strings
	inputTargets map[string]map[string]bool            // input var -> state vars it can assign
}

// binding is a call argument bound to a closure/func parameter.
type binding struct {
	expr  ast.Expr
	scope *ast.FuncDecl
}

type ctx struct {
	from, trigger string
	scope         *ast.FuncDecl
	stack         map[ast.Node]bool
	track         string // entry scan: record assignments to this var (initPanel)
	env           map[string]binding
	views         map[string]string // local widget variable -> panel
	calls         []model.Call
	updates       []model.Update
	closeP        []string // accumulated hidden panels for the current handler
}

var triggerFields = map[string]bool{"KeyBindings": true, "OnSelect": true, "PostClose": true, "PreShow": true}

// Analyze parses every non-test .go file in dir and returns the flow
// reachable from o.Entry. Unresolved nav targets are an error.
func Analyze(dir string, o Options) (*model.Flow, error) {
	a := &analyzer{
		o: o, fset: token.NewFileSet(), panels: map[string]bool{}, panelPos: map[string]token.Pos{},
		funcs: map[string]*ast.FuncDecl{}, methods: map[string]*ast.FuncDecl{},
		closures: map[*ast.FuncDecl]map[string][]*ast.FuncLit{}, seen: map[string]bool{},
		reached: map[token.Pos]bool{}, strs: map[string]string{}, text: map[string]map[string]map[string]bool{},
		inputTargets: map[string]map[string]bool{},
	}
	a.reg = newRegistry(a.fset, o.Fixed)
	if err := a.load(dir); err != nil {
		return nil, err
	}
	entry := a.methods[o.Entry]
	if entry == nil {
		entry = a.funcs[o.Entry]
	}
	if entry == nil {
		return nil, fmt.Errorf("entry func %q not found in %s", o.Entry, dir)
	}
	a.walkBlock(entry.Body.List, nil, &ctx{scope: entry, stack: map[ast.Node]bool{}, track: "initPanel", env: map[string]binding{}, views: map[string]string{}})
	if len(a.inits) == 0 {
		return nil, fmt.Errorf("%s: no initPanel assignment found", o.Entry)
	}
	for _, fd := range a.sortedDecls() {
		a.collectTriggers(fd)
		a.collectText(fd)
	}
	return a.flow()
}

func (a *analyzer) load(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(a.fset, filepath.Join(dir, n), nil, 0)
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			name := filepath.Base(strings.Trim(im.Path.Value, `"`))
			if im.Name != nil {
				name = im.Name.Name
			}
			a.reg.imports[name] = true
		}
		ast.Inspect(f, func(x ast.Node) bool {
			if c, ok := x.(*ast.CallExpr); ok {
				if name, _ := callName(c); name == a.o.Nav {
					a.allNav = append(a.allNav, c.Pos())
				}
			}
			return true
		})
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body == nil {
					continue
				}
				if d.Recv != nil {
					a.methods[d.Name.Name] = d
				} else {
					a.funcs[d.Name.Name] = d
				}
			case *ast.GenDecl:
				if d.Tok != token.CONST {
					continue
				}
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					for i, id := range vs.Names {
						if i < len(vs.Values) {
							if bl, ok := vs.Values[i].(*ast.BasicLit); ok && bl.Kind == token.STRING {
								a.strs[id.Name], _ = strconv.Unquote(bl.Value)
							}
						}
						a.reg.consts[id.Name] = true
						if strings.HasSuffix(id.Name, "Panel") {
							a.panels[id.Name] = true
						}
					}
				}
			}
		}
	}
	return nil
}

func (a *analyzer) sortedDecls() []*ast.FuncDecl {
	var out []*ast.FuncDecl
	for _, fd := range a.funcs {
		out = append(out, fd)
	}
	for _, fd := range a.methods {
		out = append(out, fd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pos() < out[j].Pos() })
	return out
}

// collectTriggers finds handler registrations in fd and walks each handler.
func (a *analyzer) collectTriggers(fd *ast.FuncDecl) {
	owners := map[string]string{} // view var -> panel const
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr: // c.AddElement(xxxPanel, xxxV)
			if name, _ := callName(n); name == "AddElement" && len(n.Args) == 2 {
				if p, ok := n.Args[0].(*ast.Ident); ok && a.panels[p.Name] {
					owners[lastName(n.Args[1])] = p.Name
					if _, ok := a.panelPos[p.Name]; !ok {
						a.panelPos[p.Name] = n.Pos()
					}
				}
			}
		case *ast.AssignStmt: // xxxV, err := widgets.NewX(c.Gui, xxxPanel, ...)
			if len(n.Rhs) == 1 {
				if call, ok := n.Rhs[0].(*ast.CallExpr); ok && len(call.Args) > 1 {
					if p, ok := call.Args[1].(*ast.Ident); ok && a.panels[p.Name] {
						if _, set := owners[lastName(n.Lhs[0])]; !set {
							owners[lastName(n.Lhs[0])] = p.Name
						}
					}
				}
			}
		}
		return true
	})
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
			return true
		}
		sel, ok := as.Lhs[0].(*ast.SelectorExpr)
		if !ok || !triggerFields[sel.Sel.Name] {
			return true
		}
		from := owners[lastName(sel.X)]
		if from == "" {
			from = "?" + lastName(sel.X)
		}
		if sel.Sel.Name == "KeyBindings" {
			if cl, ok := as.Rhs[0].(*ast.CompositeLit); ok {
				for _, e := range cl.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						a.handler(from, keyLabel(lastName(kv.Key)), kv.Value, fd, owners)
					}
				}
			}
			return true
		}
		a.handler(from, sel.Sel.Name, as.Rhs[0], fd, owners)
		return true
	})
}

func (a *analyzer) handler(from, trigger string, e ast.Expr, fd *ast.FuncDecl, owners map[string]string) {
	views := map[string]string{}
	for v, p := range owners {
		views[v] = p
	}
	calls := []model.Call{{Func: fd.Name.Name + "." + trigger + " handler", Pos: a.pos(e.Pos())}}
	switch e.(type) {
	case *ast.Ident, *ast.SelectorExpr:
		calls = append(calls, model.Call{Func: a.reg.str(e), Pos: a.pos(e.Pos())})
	}
	a.invoke(e, nil, nil, &ctx{from: from, trigger: trigger, scope: fd, stack: map[ast.Node]bool{}, env: map[string]binding{}, views: views, calls: calls})
}

// update records assignments to the deliberately small mutable-state surface.
// Other assignments remain outside the model.
func (a *analyzer) update(lhs, rhs ast.Expr, cond *model.Cond, cx *ctx) {
	if cx.from == "" {
		return
	}
	text := norm(a.reg.str(lhs))
	var v *model.Var
	switch text {
	case "installModeOnly":
		v = a.reg.get("bool", text, true)
	case "config.Install.Mode", "config.Install.Role", "config.Install.DataDisk":
		v = a.reg.get("enum", text, true)
	default:
		return
	}
	v.Fixed = true // state starts in Init; it is not a fresh per-edge input.
	if cond.Op == "true" {
		cond = nil
	}
	cx.updates = append(cx.updates, model.Update{Var: v.Name, Val: a.updateValue(rhs, v, cx.scope), Cond: cond})
}

func (a *analyzer) updateValue(rhs ast.Expr, target *model.Var, scope *ast.FuncDecl) string {
	if id, ok := rhs.(*ast.Ident); ok {
		switch id.Name {
		case "true":
			return "TRUE"
		case "false":
			return "FALSE"
		}
		if a.reg.isConst(id) {
			a.reg.domain[target.Name][id.Name] = true
			return id.Name
		}
	}
	if s, ok := rhs.(*ast.BasicLit); ok && s.Kind == token.STRING {
		value, _ := strconv.Unquote(s.Value)
		a.reg.domain[target.Name][value] = true
		return value
	}
	if a.reg.isConst(rhs) {
		value := strings.TrimPrefix(norm(a.reg.str(rhs)), "config.")
		a.reg.domain[target.Name][value] = true
		return value
	}
	input := a.reg.get(target.Kind, norm(a.reg.str(rhs)), false)
	a.addInputDomain(rhs, scope, target)
	if a.inputTargets[input.Name] == nil {
		a.inputTargets[input.Name] = map[string]bool{}
	}
	a.inputTargets[input.Name][target.Name] = true
	return input.Name
}

// addInputDomain adds enum values compared with an input in this handler's
// enclosing function. Inputs named selected occur in several handlers, so
// their global domain must not leak unrelated values into each target state.
func (a *analyzer) addInputDomain(input ast.Expr, scope *ast.FuncDecl, target *model.Var) {
	id, ok := input.(*ast.Ident)
	if !ok || scope == nil {
		return
	}
	matches := func(e ast.Expr) bool {
		other, ok := e.(*ast.Ident)
		return ok && other.Name == id.Name
	}
	add := func(e ast.Expr) {
		if a.reg.isConst(e) {
			a.reg.domain[target.Name][strings.TrimPrefix(norm(a.reg.str(e)), "config.")] = true
		}
	}
	ast.Inspect(scope.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BinaryExpr:
			if n.Op == token.EQL || n.Op == token.NEQ {
				if matches(n.X) {
					add(n.Y)
				}
				if matches(n.Y) {
					add(n.X)
				}
			}
		case *ast.SwitchStmt:
			if !matches(n.Tag) {
				return true
			}
			for _, stmt := range n.Body.List {
				for _, value := range stmt.(*ast.CaseClause).List {
					add(value)
				}
			}
		}
		return true
	})
}

// invoke walks the body of a handler expression as if it were called with args.
func (a *analyzer) invoke(e ast.Expr, args []ast.Expr, conds []*model.Cond, cx *ctx) {
	switch e := e.(type) {
	case *ast.FuncLit:
		a.walkFunc(e, e.Type.Params, args, e.Body, conds, cx, cx.scope)
	case *ast.Ident:
		if fls := a.closuresOf(cx.scope)[e.Name]; len(fls) > 0 {
			for _, fl := range fls {
				a.walkFunc(fl, fl.Type.Params, args, fl.Body, conds, cx, cx.scope)
			}
		} else if fd := a.funcs[e.Name]; fd != nil {
			a.walkFunc(fd, fd.Type.Params, args, fd.Body, conds, cx, fd)
		} else {
			// handler held in a local var built by a factory: x := makeHandler(...)
			ast.Inspect(cx.scope.Body, func(n ast.Node) bool {
				if as, ok := n.(*ast.AssignStmt); ok {
					for i, lhs := range as.Lhs {
						if id, ok := lhs.(*ast.Ident); ok && id.Name == e.Name && i < len(as.Rhs) {
							if c, ok := as.Rhs[i].(*ast.CallExpr); ok {
								a.walkExpr(c, conds, cx)
							}
						}
					}
				}
				return true
			})
		}
	case *ast.SelectorExpr: // method value, e.g. pw.passwordVConfirmKeyBinding
		if fd := a.methods[e.Sel.Name]; fd != nil {
			a.walkFunc(fd, fd.Type.Params, args, fd.Body, conds, cx, fd)
		}
	default:
		a.walkExpr(e, conds, cx)
	}
}

func (a *analyzer) walkFunc(key ast.Node, params *ast.FieldList, args []ast.Expr, body *ast.BlockStmt, conds []*model.Cond, cx *ctx, scope *ast.FuncDecl) {
	if cx.stack[key] || len(cx.stack) > 12 {
		return
	}
	cx.stack[key] = true
	defer delete(cx.stack, key)
	savedScope, savedEnv := cx.scope, cx.env
	cx.env = map[string]binding{}
	for k, v := range savedEnv {
		cx.env[k] = v
	}
	if params != nil {
		i := 0
		for _, f := range params.List {
			for _, n := range f.Names {
				if i < len(args) {
					cx.env[n.Name] = binding{args[i], savedScope}
				}
				i++
			}
		}
	}
	cx.scope = scope
	a.walkBlock(body.List, conds, cx)
	cx.scope, cx.env = savedScope, savedEnv
}

func (a *analyzer) walkBlock(list []ast.Stmt, conds []*model.Cond, cx *ctx) {
	for _, s := range list {
		a.walkStmt(s, conds, cx)
		// `if c { return ... }` without else: the rest of the block runs under !c.
		if is, ok := s.(*ast.IfStmt); ok && is.Else == nil && terminates(is.Body) && !mentionsErr(is.Cond) {
			conds = with(conds, not(a.reg.cond(is.Cond)))
		}
	}
}

func (a *analyzer) walkStmt(s ast.Stmt, conds []*model.Cond, cx *ctx) {
	switch s := s.(type) {
	case *ast.BlockStmt:
		a.walkBlock(s.List, conds, cx)
	case *ast.IfStmt:
		if s.Init != nil {
			a.walkStmt(s.Init, conds, cx)
		}
		c := a.reg.cond(s.Cond)
		if diskStatePanelCondition(s.Cond) {
			role := a.reg.get("enum", "config.Install.Role", true)
			a.reg.domain[role.Name]["RoleWitness"] = true
			c = and(c, not(&model.Cond{Op: "var", Var: role.Name, Val: "RoleWitness"}))
		}
		a.walkBlock(s.Body.List, with(conds, c), cx)
		if s.Else != nil {
			a.walkStmt(s.Else, with(conds, not(c)), cx)
		}
	case *ast.SwitchStmt:
		if s.Init != nil {
			a.walkStmt(s.Init, conds, cx)
		}
		var cases []*model.Cond
		for _, st := range s.Body.List {
			var parts []*model.Cond
			for _, v := range st.(*ast.CaseClause).List {
				parts = append(parts, a.reg.caseCond(s.Tag, v))
			}
			if len(parts) > 0 {
				cases = append(cases, or(parts...))
			}
		}
		i := 0
		for _, st := range s.Body.List {
			cc := st.(*ast.CaseClause)
			c := condTrue // default: no other case matched
			if len(cc.List) > 0 {
				c = cases[i]
				i++
			} else if len(cases) > 0 {
				c = not(or(cases...))
			}
			a.walkBlock(cc.Body, with(conds, c), cx)
		}
	case *ast.TypeSwitchStmt:
		for _, st := range s.Body.List {
			a.walkBlock(st.(*ast.CaseClause).Body, conds, cx)
		}
	case *ast.SelectStmt:
		for _, st := range s.Body.List {
			a.walkBlock(st.(*ast.CommClause).Body, conds, cx)
		}
	case *ast.ForStmt:
		a.walkBlock(s.Body.List, conds, cx)
	case *ast.RangeStmt:
		a.walkBlock(s.Body.List, conds, cx)
	case *ast.LabeledStmt:
		a.walkStmt(s.Stmt, conds, cx)
	case *ast.AssignStmt:
		for i, lhs := range s.Lhs {
			if cx.track != "" && lastName(lhs) == cx.track && i < len(s.Rhs) {
				if id, ok := s.Rhs[i].(*ast.Ident); ok && a.panels[id.Name] {
					a.inits = append(a.inits, initCase{id.Name, and(conds...), s.Pos()})
				}
			}
			if i < len(s.Rhs) {
				a.update(lhs, s.Rhs[i], and(conds...), cx)
			}
		}
		for i, rhs := range s.Rhs {
			if i < len(s.Lhs) {
				if _, isFn := rhs.(*ast.FuncLit); isFn {
					continue // closure definition, walked only when invoked
				}
				if sel, ok := s.Lhs[i].(*ast.SelectorExpr); ok && triggerFields[sel.Sel.Name] {
					continue // handler registration, walked by collectTriggers
				}
			}
			a.walkExpr(rhs, conds, cx)
		}
	default:
		a.walkExpr(s, conds, cx)
	}
}

func (a *analyzer) walkExpr(n ast.Node, conds []*model.Cond, cx *ctx) {
	ast.Inspect(n, func(x ast.Node) bool {
		switch x := x.(type) {
		case *ast.FuncLit: // e.g. once.Do(func() { ... }), g.Update(func(...) { ... })
			a.walkFunc(x, nil, nil, x.Body, conds, cx, cx.scope)
			return false
		case *ast.CallExpr:
			a.call(x, conds, cx)
		}
		return true
	})
}

func (a *analyzer) call(call *ast.CallExpr, conds []*model.Cond, cx *ctx) {
	name, isSel := callName(call)
	before := cx.calls
	cx.calls = append(append([]model.Call(nil), before...), model.Call{Func: a.reg.str(call.Fun), Pos: a.pos(call.Pos())})
	defer func() { cx.calls = before }()
	if name == a.o.Nav {
		if cx.from != "" {
			a.reached[call.Pos()] = true
			// diskPageVisiblePanels returns role-conditional panel sets; split the edge
			// only for the dynamic spread showNext(c, panelsToShow...) call, not the
			// static showNext(c, diskFatalPanel) early-return in the same function.
			if cx.scope != nil && cx.scope.Name.Name == "showDiskPage" {
				_, dyn := a.targets(call, cx)
				if dyn {
					a.emitDiskPageEdges(call, conds, cx)
					return
				}
			}
			to, dyn := a.targets(call, cx)
			show := a.showPanels(call, cx)
			a.emit(edge{from: cx.from, trigger: cx.trigger, cond: and(conds...), to: to, updates: append([]model.Update(nil), cx.updates...), show: show, closeP: append([]string(nil), cx.closeP...), dynamic: dyn, pos: call.Pos(), calls: append([]model.Call(nil), cx.calls...)})
		}
		return
	}
	if name == "CloseElements" || name == "CloseElement" {
		for _, arg := range call.Args {
			for _, p := range a.resolve(arg, cx.scope, cx.env, map[ast.Node]bool{}) {
				cx.closeP = appendUniq(cx.closeP, p)
			}
		}
		return
	}
	if name == "Close" && isSel {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if p := cx.views[lastName(sel.X)]; p != "" {
				cx.closeP = appendUniq(cx.closeP, p)
			}
		}
		return
	}
	if cx.track != "" {
		return // entry scan: don't descend into setPanels etc.
	}
	if isSel {
		if fd := a.methods[name]; fd != nil {
			a.walkFunc(fd, fd.Type.Params, call.Args, fd.Body, conds, cx, fd)
		}
	} else {
		a.invoke(call.Fun, call.Args, conds, cx)
	}
	for _, arg := range call.Args { // closures passed as callbacks
		if id, ok := arg.(*ast.Ident); ok && len(a.closuresOf(cx.scope)[id.Name]) > 0 {
			a.invoke(id, nil, conds, cx)
		}
	}
}

// emitDiskPageEdges splits the showDiskPage's showNext call into two role-conditional
// edges: one for Witness (only diskPanel) and one for all other roles (over-approximated).
// This avoids the false over-approximation that lets TLC reach dataDiskPanel in Witness mode.
func (a *analyzer) emitDiskPageEdges(call *ast.CallExpr, conds []*model.Cond, cx *ctx) {
	roleWitness := &model.Cond{Op: "var", Var: "config_Install_Role", Val: "RoleWitness"}
	// Ensure the domain value is registered so the TLA+ type constraint includes it.
	if v, ok := a.reg.byKey["enum|config.Install.Role"]; ok {
		a.reg.domain[v.Name]["RoleWitness"] = true
	}
	// Witness: only diskPanel is shown and focused.
	a.emit(edge{
		from: cx.from, trigger: cx.trigger,
		cond:    and(append(conds, roleWitness)...),
		to:      []string{"diskPanel"},
		updates: append([]model.Update(nil), cx.updates...),
		show:    []string{"diskPanel"},
		closeP:  append([]string(nil), cx.closeP...),
		pos:     call.Pos(),
		calls:   append([]model.Call(nil), cx.calls...),
	})
	// Non-Witness: all disk panels possible (over-approximated, dynamic).
	to, dyn := a.targets(call, cx)
	show := a.showPanels(call, cx)
	a.emit(edge{
		from: cx.from, trigger: cx.trigger,
		cond: and(append(conds, not(roleWitness))...),
		to:   to, updates: append([]model.Update(nil), cx.updates...), show: show, closeP: append([]string(nil), cx.closeP...),
		dynamic: dyn, pos: call.Pos(), calls: append([]model.Call(nil), cx.calls...),
	})
}

// targets resolves the panel that gets focus: the last nav argument. A
// non-literal arg is resolved through parameter bindings, local assignments
// and called funcs (over-approximated, marked dynamic).
func (a *analyzer) targets(call *ast.CallExpr, cx *ctx) ([]string, bool) {
	if len(call.Args) < 2 {
		return []string{"UNRESOLVED(no panel)"}, true
	}
	last := call.Args[len(call.Args)-1]
	if id, ok := last.(*ast.Ident); ok && a.panels[id.Name] {
		return []string{id.Name}, false
	}
	found := a.resolve(last, cx.scope, cx.env, map[ast.Node]bool{})
	if len(found) == 0 {
		return []string{"UNRESOLVED(" + a.reg.str(last) + ")"}, true
	}
	sort.Strings(found)
	return found, true
}

// showPanels returns all panel names from the showNext call args (excluding the Console arg).
func (a *analyzer) showPanels(call *ast.CallExpr, cx *ctx) []string {
	if len(call.Args) < 2 {
		return nil
	}
	var out []string
	for _, arg := range call.Args[1:] {
		for _, p := range a.resolve(arg, cx.scope, cx.env, map[ast.Node]bool{}) {
			out = appendUniq(out, p)
		}
	}
	return out
}

func (a *analyzer) resolve(e ast.Expr, scope *ast.FuncDecl, env map[string]binding, seen map[ast.Node]bool) []string {
	if e == nil || seen[e] {
		return nil
	}
	seen[e] = true
	var out []string
	add := func(ps []string) {
		for _, p := range ps {
			out = appendUniq(out, p)
		}
	}
	switch e := e.(type) {
	case *ast.Ident:
		if a.panels[e.Name] {
			return []string{e.Name}
		}
		if b, ok := env[e.Name]; ok {
			return a.resolve(b.expr, b.scope, nil, seen)
		}
		// local variable: every assignment to it (x := ..., x = ..., x[i] = ...)
		ast.Inspect(scope.Body, func(n ast.Node) bool {
			if as, ok := n.(*ast.AssignStmt); ok {
				for i, lhs := range as.Lhs {
					if ix, ok := lhs.(*ast.IndexExpr); ok {
						lhs = ix.X
					}
					if id, ok := lhs.(*ast.Ident); ok && id.Name == e.Name && i < len(as.Rhs) {
						add(a.resolve(as.Rhs[i], scope, env, seen))
					}
				}
			}
			return true
		})
	case *ast.CompositeLit:
		for _, el := range e.Elts {
			add(a.resolve(el, scope, env, seen))
		}
	case *ast.IndexExpr:
		add(a.resolve(e.X, scope, env, seen))
	case *ast.BinaryExpr:
		add(a.resolve(e.X, scope, env, seen))
		add(a.resolve(e.Y, scope, env, seen))
	case *ast.CallExpr:
		name, _ := callName(e)
		switch {
		case name == "append" || name == "make":
			for _, arg := range e.Args {
				add(a.resolve(arg, scope, env, seen))
			}
		case len(a.closuresOf(scope)[name]) > 0:
			for _, fl := range a.closuresOf(scope)[name] {
				add(a.returns(fl.Body, scope, seen))
			}
		case a.funcs[name] != nil:
			add(a.returns(a.funcs[name].Body, a.funcs[name], seen))
		}
	}
	return out
}

// returns resolves the panels a function body can return (top-level body only).
func (a *analyzer) returns(body *ast.BlockStmt, scope *ast.FuncDecl, seen map[ast.Node]bool) []string {
	var out []string
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) > 0 {
			for _, p := range a.resolve(r.Results[0], scope, nil, seen) {
				out = appendUniq(out, p)
			}
		}
		return true
	})
	return out
}

func (a *analyzer) closuresOf(fd *ast.FuncDecl) map[string][]*ast.FuncLit {
	if m, ok := a.closures[fd]; ok {
		return m
	}
	m := map[string][]*ast.FuncLit{}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok {
			for i, lhs := range as.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && i < len(as.Rhs) {
					if fl, ok := as.Rhs[i].(*ast.FuncLit); ok {
						m[id.Name] = append(m[id.Name], fl)
					}
				}
			}
		}
		return true
	})
	a.closures[fd] = m
	return m
}

func (a *analyzer) emit(e edge) {
	k := e.from + "|" + e.trigger + "|" + condKey(e.cond) + "|" + strings.Join(e.to, ",") + "|" + a.pos(e.pos) + "|" + fmt.Sprint(e.calls)
	if !a.seen[k] {
		a.seen[k] = true
		a.edges = append(a.edges, e)
	}
}

// flow keeps what is reachable from the init panels and builds the model.
func (a *analyzer) flow() (*model.Flow, error) {
	adj := map[string][]string{}
	for _, e := range a.edges {
		adj[e.from] = append(adj[e.from], e.to...)
	}
	reach := map[string]bool{}
	var q []string
	for _, i := range a.inits {
		q = append(q, i.panel)
	}
	for len(q) > 0 {
		p := q[0]
		q = q[1:]
		if !reach[p] {
			reach[p] = true
			q = append(q, adj[p]...)
		}
	}

	f := &model.Flow{}
	used := map[string]bool{}
	var unresolved []string
	for _, e := range a.edges {
		if !reach[e.from] {
			continue
		}
		for _, t := range e.to {
			if strings.HasPrefix(t, "UNRESOLVED") {
				unresolved = append(unresolved, a.pos(e.pos)+": "+t)
			}
		}
		usedVars(e.cond, used)
		for _, u := range e.updates {
			used[u.Var] = true
			usedVars(u.Cond, used)
			if a.reg.varByName(u.Val) != nil {
				used[u.Val] = true
			}
		}
		f.Edges = append(f.Edges, model.Edge{From: e.from, Trigger: e.trigger, Cond: e.cond, To: e.to, Dynamic: e.dynamic, Pos: a.pos(e.pos), Calls: e.calls, Updates: e.updates, Show: e.show, Close: e.closeP})
	}
	if len(unresolved) > 0 {
		sort.Strings(unresolved)
		return nil, fmt.Errorf("unresolved nav target(s):\n  %s", strings.Join(unresolved, "\n  "))
	}
	sort.SliceStable(f.Edges, func(i, j int) bool {
		x, y := f.Edges[i], f.Edges[j]
		if x.Pos != y.Pos {
			return posLess(x.Pos, y.Pos)
		}
		return x.From+x.Trigger+condKey(x.Cond) < y.From+y.Trigger+condKey(y.Cond)
	})
	for i := range f.Edges {
		f.Edges[i].ID = i + 1
	}
	for _, i := range a.inits {
		usedVars(i.cond, used)
		f.Init = append(f.Init, model.Init{Panel: i.panel, Cond: i.cond, Pos: a.pos(i.pos)})
	}
	a.mergeUpdateDomains()
	f.Vars = a.reg.vars(used)
	for p := range reach {
		pos := ""
		if tp, ok := a.panelPos[p]; ok {
			pos = a.pos(tp)
		}
		f.Panels = append(f.Panels, model.Panel{Name: p, Pos: pos})
	}
	sort.Slice(f.Panels, func(i, j int) bool { return f.Panels[i].Name < f.Panels[j].Name })
	f.Titles, f.Labels, f.Contents = a.texts("title"), a.texts("label"), a.texts("content")
	f.Coverage = model.Coverage{Total: len(a.allNav), Missed: []string{}}
	for _, p := range a.allNav {
		if a.reached[p] {
			f.Coverage.Reached++
		} else {
			f.Coverage.Missed = append(f.Coverage.Missed, a.pos(p))
		}
	}
	sort.Slice(f.Coverage.Missed, func(i, j int) bool { return posLess(f.Coverage.Missed[i], f.Coverage.Missed[j]) })
	return f, nil
}

// mergeUpdateDomains gives an input assigned into a state enum every value
// accepted by its target. The renderer narrows mixed inputs per target.
func (a *analyzer) mergeUpdateDomains() {
	for input, targets := range a.inputTargets {
		for target := range targets {
			for value := range a.reg.domain[target] {
				a.reg.domain[input][value] = true
			}
		}
	}
}

// --- helpers ---

// pos is "file.go:line", file relative to the analyzed dir.
func (a *analyzer) pos(p token.Pos) string {
	ps := a.fset.Position(p)
	return fmt.Sprintf("%s:%d", filepath.Base(ps.Filename), ps.Line)
}

func posLess(x, y string) bool {
	fx, lx, _ := strings.Cut(x, ":")
	fy, ly, _ := strings.Cut(y, ":")
	if fx != fy {
		return fx < fy
	}
	nx, _ := strconv.Atoi(lx)
	ny, _ := strconv.Atoi(ly)
	return nx < ny
}

func callName(c *ast.CallExpr) (string, bool) {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f.Name, false
	case *ast.SelectorExpr:
		return f.Sel.Name, true
	}
	return "", false
}

// diskStatePanelCondition recognizes the state.panels guard produced by
// diskPageState. Witness state returns only diskPanel, so any other member is
// unreachable for Witness even though the AST cannot resolve the slice.
func diskStatePanelCondition(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 2 {
		return false
	}
	name, _ := callName(call)
	if name != "Contains" {
		return false
	}
	sel, ok := call.Args[0].(*ast.SelectorExpr)
	return ok && lastName(sel.X) == "state" && sel.Sel.Name == "panels"
}

func lastName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func keyLabel(k string) string {
	switch k {
	case "KeyEnter":
		return "Enter"
	case "KeyEsc":
		return "Esc"
	case "KeyArrowUp":
		return "Up"
	case "KeyArrowDown":
		return "Down"
	case "KeyTab":
		return "Tab"
	}
	return k
}

func terminates(b *ast.BlockStmt) bool {
	if len(b.List) == 0 {
		return false
	}
	_, ok := b.List[len(b.List)-1].(*ast.ReturnStmt)
	return ok
}

// mentionsErr skips `if err != nil { return }` so error paths don't add !cond noise.
func mentionsErr(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "err" {
			found = true
		}
		return !found
	})
	return found
}

func with(conds []*model.Cond, c *model.Cond) []*model.Cond {
	return append(append([]*model.Cond{}, conds...), c)
}

func appendUniq(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// str resolves a string literal or a package-level string const.
func (a *analyzer) str(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			return s, err == nil
		}
	case *ast.Ident:
		s, ok := a.strs[e.Name]
		return s, ok
	}
	return "", false // shortcut: dynamic text (Sprintf, vars) is not tracked
}

func (a *analyzer) addText(kind, panel string, e ast.Expr) {
	s, ok := a.str(e)
	if !ok || s == "" {
		return
	}
	if a.text[kind] == nil {
		a.text[kind] = map[string]map[string]bool{}
	}
	if a.text[kind][panel] == nil {
		a.text[kind][panel] = map[string]bool{}
	}
	a.text[kind][panel][s] = true
}

func (a *analyzer) texts(kind string) map[string][]string {
	out := map[string][]string{}
	for p, set := range a.text[kind] {
		for s := range set {
			out[p] = append(out[p], s)
		}
		sort.Strings(out[p])
	}
	return out
}

// collectText records static text per panel: input labels (NewInput/NewDropDown),
// page titles (setContentByName(titlePanel, X) inside a panel's PreShow), and
// content of any other panel (setContentByName(P, X), or V.SetContent(X) for
// V := widgets.NewPanel(g, P)).
func (a *analyzer) collectText(fd *ast.FuncDecl) {
	owners := map[string]string{} // view var -> panel const
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Rhs) != 1 {
			return true
		}
		call, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok || len(call.Args) < 2 {
			return true
		}
		name, _ := callName(call)
		p, ok := call.Args[1].(*ast.Ident)
		if !ok || !a.panels[p.Name] || !strings.HasPrefix(name, "New") {
			return true
		}
		owners[lastName(as.Lhs[0])] = p.Name
		if (name == "NewInput" || name == "NewDropDown") && len(call.Args) > 2 {
			a.addText("label", p.Name, call.Args[2])
		}
		return true
	})
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			name, _ := callName(n)
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && name == "SetContent" && len(n.Args) == 1 {
				if p := owners[lastName(sel.X)]; p != "" {
					a.addText("content", p, n.Args[0])
				}
			}
			if name == "setContentByName" && len(n.Args) == 2 {
				if p, ok := n.Args[0].(*ast.Ident); ok && a.panels[p.Name] && p.Name != "titlePanel" {
					a.addText("content", p.Name, n.Args[1])
				}
			}
		case *ast.AssignStmt:
			sel, ok := n.Lhs[0].(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "PreShow" || len(n.Rhs) != 1 || owners[lastName(sel.X)] == "" {
				return true
			}
			owner := owners[lastName(sel.X)]
			ast.Inspect(n.Rhs[0], func(m ast.Node) bool {
				if c, ok := m.(*ast.CallExpr); ok && len(c.Args) == 2 {
					if name, _ := callName(c); name == "setContentByName" {
						if p, ok := c.Args[0].(*ast.Ident); ok && p.Name == "titlePanel" {
							a.addText("title", owner, c.Args[1])
						}
					}
				}
				return true
			})
		}
		return true
	})
}
