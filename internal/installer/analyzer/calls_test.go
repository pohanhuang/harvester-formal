package analyzer

import (
	"reflect"
	"testing"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

func TestCallChainsMethodValue(t *testing.T) {
	dir := writePkg(t, miniHead+`
func shared(c *Console) error { return showNext(c, bPanel) }
func (p *Bridge) enter() error { return shared(p.c) }
func addA(c *Console) error {
	aV, err := widgets.NewSelect(c.Gui, aPanel, "", nil)
	aV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: bridge.enter,
	}
	c.AddElement(aPanel, aV)
	return err
}`)
	f, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext"})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Edges) != 1 {
		t.Fatalf("edges = %+v", f.Edges)
	}
	var names []string
	for _, call := range f.Edges[0].Calls {
		names = append(names, call.Func)
	}
	if want := []string{"addA.Enter handler", "bridge.enter", "shared", "showNext"}; !reflect.DeepEqual(names, want) {
		t.Errorf("calls = %v, want %v", names, want)
	}
}

func TestCallChains(t *testing.T) {
	dir := writePkg(t, miniHead+`
func shared(c *Console) error { return showNext(c, bPanel) }
func addA(c *Console) error {
	aV, err := widgets.NewSelect(c.Gui, aPanel, "", nil)
	next := func() error { return shared(c) }
	aV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			next()
			return next()
		},
		gocui.KeyEsc: func(_ *gocui.Gui, _ *gocui.View) error {
			return showNext(c, aPanel)
		},
	}
	c.AddElement(aPanel, aV)
	return err
}`)
	f, err := Analyze(dir, Options{Entry: "layoutInstall", Nav: "showNext"})
	if err != nil {
		t.Fatal(err)
	}
	var enter []model.Edge
	for _, e := range f.Edges {
		var names []string
		for _, c := range e.Calls {
			names = append(names, c.Func)
			if c.Pos == "" {
				t.Error("call frame has no source location")
			}
		}
		if e.Trigger == "Enter" {
			enter = append(enter, e)
			if want := []string{"addA.Enter handler", "next", "shared", "showNext"}; !reflect.DeepEqual(names, want) {
				t.Errorf("Enter calls = %v, want %v", names, want)
			}
		} else if want := []string{"addA.Esc handler", "showNext"}; !reflect.DeepEqual(names, want) {
			t.Errorf("Esc calls = %v, want %v (must not leak Enter frames)", names, want)
		}
	}
	if len(enter) != 2 {
		t.Fatalf("got %d Enter edges, want 2 distinct callers of the same navigation site", len(enter))
	}
	if enter[0].Calls[1].Pos == enter[1].Calls[1].Pos {
		t.Errorf("lost distinct call sites: %+v and %+v", enter[0].Calls, enter[1].Calls)
	}
}
