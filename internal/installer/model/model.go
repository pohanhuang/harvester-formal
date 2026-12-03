// Package model is the JSON contract between the analyzer, the TLA+ renderer
// and the TLC runner.
package model

// Cond is a condition tree. Op is one of "and", "or", "not", "var", "true".
// For "var", Var names a Var; Val is the enum value ("" for a bool var).
type Cond struct {
	Op   string  `json:"op"`
	Args []*Cond `json:"args,omitempty"`
	Var  string  `json:"var,omitempty"`
	Val  string  `json:"val,omitempty"`
}

// Var is one Go condition atom turned into a TLA+ variable.
type Var struct {
	Name   string   `json:"name"`             // TLA+ identifier
	Go     string   `json:"go"`               // normalized Go text
	Kind   string   `json:"kind"`             // "bool" | "enum"
	Domain []string `json:"domain,omitempty"` // enum only, sorted, includes "OTHER"
	Fixed  bool     `json:"fixed"`            // chosen once in Init vs per step
}

type Panel struct {
	Name string `json:"name"`
	Pos  string `json:"pos"` // where the panel is registered (AddElement)
}

type Init struct {
	Panel string `json:"panel"`
	Cond  *Cond  `json:"cond"`
	Pos   string `json:"pos"`
}

// Update records one state-variable assignment made by a nav handler.
type Update struct {
	Var  string `json:"var"`            // TLA+ variable name
	Val  string `json:"val,omitempty"`  // literal value or input-variable name
	Cond *Cond  `json:"cond,omitempty"` // set when assignment is conditional
}

// Call identifies a statically resolved handler or callee at its source site.
type Call struct {
	Func string `json:"func"`
	Pos  string `json:"pos"`
}

type Edge struct {
	ID      int      `json:"id"`
	From    string   `json:"from"`
	Trigger string   `json:"trigger"`
	Cond    *Cond    `json:"cond"`
	To      []string `json:"to"`
	Dynamic bool     `json:"dynamic"`
	Pos     string   `json:"pos"`
	Calls   []Call   `json:"calls,omitempty"`
	Updates []Update `json:"updates,omitempty"` // state changes on this transition
	Show    []string `json:"show,omitempty"`    // all panels passed to showNext
	Close   []string `json:"close,omitempty"`   // panels passed to CloseElements
}

type Coverage struct {
	Total   int      `json:"total"`
	Reached int      `json:"reached"`
	Missed  []string `json:"missed"`
}

type Flow struct {
	Vars     []Var    `json:"vars"`
	Panels   []Panel  `json:"panels"`
	Init     []Init   `json:"init"`
	Edges    []Edge   `json:"edges"`
	Coverage Coverage `json:"coverage"`

	// Static text per panel, from the source: page titles, input labels and
	// content of non-page panels. Dynamic text is not tracked.
	Titles   map[string][]string `json:"titles"`
	Labels   map[string][]string `json:"labels"`
	Contents map[string][]string `json:"contents"`
}

// VarByName returns the var with the given TLA+ name, or nil.
func (f *Flow) VarByName(n string) *Var {
	for i := range f.Vars {
		if f.Vars[i].Name == n {
			return &f.Vars[i]
		}
	}
	return nil
}
