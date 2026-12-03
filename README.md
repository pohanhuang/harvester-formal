# hformal

Go AST → TLA+ → TLC. hformal automates TLA+ model generation by statically
parsing Go source with `go/parser` and `go/ast`, then model-checks the generated
model and maps counterexamples back to Go `file:line` locations.

## Current support

The current AST frontend supports **Harvester installer TUI navigation**:
it extracts panels, handlers, conditions, and `showNext` transitions. Generic
concurrent Go code, goroutine/channel protocols, Kubernetes reconcilers, and
CR lifecycle semantics need future frontends and are not supported yet.

## Repository layout

```text
cmd/hformal/             CLI: analyze and check commands
internal/installer/      installer-specific analysis and TLC pipeline
  analyzer/              Go AST → panel-flow graph
  model/                 panel-flow data types
  tla/                   panel-flow graph → installer.tla
  tlc/                   TLC runner and Go source-location reporting
specs/installer/         installer configuration, properties, and generated model
  hformal.json           analysis target configuration
  Properties.tla         hand-written correctness rules
  MC.cfg                 TLC configuration
  installer.tla                generated navigation model
  flow.json              generated analysis data
Makefile                  build, analyze, check, and test targets
```

## Run

```
make build                                   # → bin/hformal
bin/hformal check specs/installer --src ~/harvester/harvester
```

or `make check COMPONENT=installer SRC=~/harvester/harvester` (build + check),
or `go install ./cmd/hformal` and run `hformal check ...` from anywhere.

```
hformal analyze <spec-dir> [--src <source-root>]   # writes flow.json + installer.tla
hformal check   <spec-dir> [--src <source-root>] [--verbose]   # analyze, then TLC
```

`<spec-dir>/hformal.json`:

```json
{ "dir": "pkg/installer/console", "entry": "layoutInstall", "nav": "showNext", "fixed": ["alreadyInstalled"] }
```

`dir` is relative to `--src` (default `$HFORMAL_SRC`, else the current dir).
Exit codes: 0 ok, 1 tool error / unreached nav site, 2 TLC violation.

Needs Go and Java. TLC jar: `$TLA2TOOLS`, default `~/hack-tla+/tla2tools.jar`.

## How it works

The implementation is intentionally TUI-specific:

```text
internal/installer/analyzer → internal/installer/model → internal/installer/tla → internal/installer/tlc
```

- `analyzer` extracts Harvester installer panel navigation from Go source.
- `model` holds the extracted installer panel-flow graph.
- `tla` renders that graph as `installer.tla`.
- `tlc` runs TLC and maps its actions back to Go call sites.

1. Parse every non-test `.go` file. Start from `--entry`; its `initPanel = X`
   assignments (with enclosing conditions) become `Init`.
2. Every handler (`KeyBindings`, `OnSelect`, `PreShow`, `PostClose`) is walked
   through closures, factories, methods and param bindings. Each `--nav` call
   becomes an edge: from-panel, trigger, enclosing `if`/`switch`/early-return
   conditions, target = the last panel argument (the one that gets focus).
3. Each condition leaf becomes a variable. `X == Const` → enum var `X`
   (domain: every const compared against `X`, plus `"OTHER"`); anything else →
   bool. `p.c.config.X`, `c.config.X` and `config.X` are one variable.
4. **Config atoms** (mention `config.`, or an ident from `--fixed`) are state
   variables chosen in `Init`: "what kind of install is this". Navigation
   handlers can additionally update `Mode`, `Role`, `installModeOnly`, and
   `DataDisk`. **Input atoms** (everything else) are re-chosen on every step
   with `\E`: "the user can type anything, retry anything".
5. `check` runs TLC on `Properties.tla` + `MC.cfg` and maps each `E_n` action in
   the trace back to the Go call site.

## Files per component (`specs/<component>/`)

| file | |
|---|---|
| `Properties.tla` | hand-written: Terminal, invariants |
| `hformal.json` | hand-written: source dir, entry, nav, fixed idents |
| `MC.cfg` | TLC config |
| `explain.json` | optional property explanations and relevant state fields |
| `flow.json` | generated |
| `installer.tla` | generated, DO NOT EDIT |

Installer properties: `TypeInvariant`, `JoinNeverCreateOnly`,
`WitnessDiskPage`, `InstallOnlyNeverCreateOnly`, `EventuallyInstall`,
`ConfirmReachesInstall`, and no deadlock (TLC default).

`EventuallyInstall` is checked as an invariant: from every reachable state some
path still leads to a Terminal panel. That is what `<>Terminal` means under
per-edge strong fairness (the user eventually takes any forward key that stays
available). A literal `<>` with 250 `SF` conjuncts is exponential in TLC.
Dead ends are left to the deadlock check, so this only flags inescapable loops.

## Reading failures

The default report shows **Expected**, **Why it failed**, the **Violation state**,
and the **Counterexample path**. Each mapped step includes a source call chain
from the registered handler through helpers to the navigation call, with absolute
Go source locations. State changes compare adjacent trace states; unrelated input
atoms are hidden.

A component can provide `explain.json` next to `Properties.tla`:

```json
{
  "ConfirmReachesInstall": {
    "expectation": "At confirmInstallPanel, installPanel must remain reachable.",
    "why": "The model reached confirmInstallPanel with no remaining path to installPanel.",
    "focus": ["panel", "config_Install_Mode", "installModeOnly"]
  }
}
```

`expectation` states the property requirement, not a stronger assumed direct UI
transition. `why` explains the failed condition; actual values come from TLC and
are printed separately. `focus` selects state fields for the final state and
changes. Missing descriptions fall back to a generic explanation; invalid JSON,
unknown metadata fields, or empty expectations are tool errors. Keep metadata in
sync with property names and semantics. The built-in installer includes it.

**Related outgoing transitions** are statically extracted branches from the
violation panel, with symbolic guards. They are **not additional executed trace
steps**, and a guard may not be enabled in the final state. These branches help
locate suspicious code; they do not establish a unique root cause. Dynamically
resolved targets are marked over-approximated. Source call chains are not runtime
stacks, and `OTHER` is an abstract value, not a literal installer setting.

Use `hformal check installer --src <source-root> --verbose` to also print all
model atoms and the raw TLC output. Tool errors retain their full diagnostics;
exit codes remain 0 (pass), 1 (tool error), and 2 (property violation).

## Known over-approximations

- Input atoms are independent per step (no memory of earlier input); assignments
  to the tracked navigation state are preserved.
- Dynamic targets (`showNext(c, panels...)`) allow any resolved panel.
- Atoms with identical normalized text are merged even if they mean different things.

## Current result (installer)

92/92 `showNext` sites reached, 39 panels, 289 provenance-distinct edges, with
visible-panel and mode-switch properties checked by TLC. Shared navigation sites
retain separate edges when reached through different source call chains.
