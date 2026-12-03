// Package specs embeds the hand-written component specs so an installed
// hformal can run `hformal check installer` without this repo checked out.
package specs

import "embed"

//go:embed installer/Properties.tla installer/MC.cfg installer/Nav.cfg installer/hformal.json installer/explain.json
var FS embed.FS
