package tlc

import (
	"fmt"
	"sort"
	"strings"

	"github.com/harvester/harvester-formal/internal/installer/model"
)

// downLikeEnter is a static check on the extracted edges, not a TLC property:
// on each listed panel, Down must lead to the same panels as Enter.
func downLikeEnter(f *model.Flow, panels []string) *Result {
	known := map[string]bool{}
	for _, p := range f.Panels {
		known[p.Name] = true
	}
	var bad []string
	for _, p := range panels {
		if !known[p] {
			return &Result{Kind: "error", Report: fmt.Sprintf("downLikeEnter: unknown panel %q in hformal.json", p)}
		}
		enter, enterAt := targets(f, p, "Enter")
		down, downAt := targets(f, p, "Down")
		if enter != down {
			bad = append(bad, fmt.Sprintf("  %s\n    %s\n    %s", p, strings.TrimSpace("Enter -> "+enter+"  "+enterAt), strings.TrimSpace("Down  -> "+down+"  "+downAt)))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return &Result{Kind: "static DownLikeEnter", Report: "[FAIL] DownLikeEnter (static check on extracted key bindings)\n\n" +
		"[Expected]\n  On the panels listed in hformal.json downLikeEnter, Down must lead to the same panels as Enter.\n\n" +
		"[Why it failed]\n" + strings.Join(bad, "\n") + "\n\n" +
		"[Notes]\n  Positions are the key-binding handlers; a missing Down usually means the gocui.KeyArrowDown binding was removed.\n"}
}

// targets returns the sorted target panels of p's edges for key, and the first handler position.
func targets(f *model.Flow, p, key string) (string, string) {
	set := map[string]bool{}
	at := ""
	for _, e := range f.Edges {
		if e.From != p || e.Trigger != key {
			continue
		}
		for _, t := range e.To {
			set[t] = true
		}
		if at == "" && len(e.Calls) > 0 {
			at = e.Calls[0].Pos
		}
	}
	if len(set) == 0 {
		return "(no binding)", ""
	}
	var ts []string
	for t := range set {
		ts = append(ts, t)
	}
	sort.Strings(ts)
	return strings.Join(ts, "|"), at
}
