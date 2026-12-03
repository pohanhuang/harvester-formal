# Readable Counterexamples Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Explain failed properties, counterexample paths, and the corresponding Go call chains without inventing runtime evidence.

**Architecture:** Keep optional property descriptions alongside specs. Extend existing analyzer edges with call provenance. Parse TLC states once and render a focused generic report; CLI supplies metadata, absolute source roots, and verbose mode.

**Tech Stack:** Existing Go standard library, Go AST, TLC; no new dependencies.

**Spec:** docs/superpowers/specs/2026-12-03-readable-counterexamples-design.md

## Global Constraints

- Preserve the pre-existing modified installer generated artifacts and CLI exit codes 0/1/2.
- Expected text describes the property, not an assumed direct transition; label static outgoing edges separately from executed counterexample steps.
- No runtime instrumentation, whole-program graph, template language, plugins, or automatic root-cause claims.
- Optional explain.json; missing entries fall back, invalid files fail with their path.
- Source positions in CLI reports are absolute; multiline state values and liveness markers remain available.

## Review Focus

- Distinct handlers/call sites reaching one nav site must keep distinct provenance; Task 1 tests shared helper and nested closure.
- Missing metadata or unknown action IDs must still give an honest report; Task 2 tests fallback.
- Initial-state violations and multiline TLC sets must not lose values; Task 2 tests parsing.
- Static outgoing edges must not be presented as executed steps; Task 2 tests the separate heading.
- Embedded specs and positional/flag order must support metadata and verbose without changing exit codes; Task 3 tests both.

---

### Task 1: Retain source call chains on navigation edges

**Files:** internal/installer/model/model.go; internal/installer/analyzer/analyzer.go; internal/installer/analyzer/analyzer_test.go; internal/installer/analyzer/testdata/flow.golden.json.

**Interfaces:** Produces `model.Call{Func string, Pos string}` and `model.Edge.Calls []Call`. Handler frame names describe registration; subsequent frames name callees at their call sites. Last frame is the navigation call.

- [x] Add failing analyzer tests that assert ordered handler/helper/nav frames, two call sites to one helper remaining distinct, closure provenance, and no handler leakage.
- [x] Run `go test ./internal/installer/analyzer -run 'TestCallChains' -count=1`; expected FAIL before implementation.
- [x] Extend ctx and edge with ordered calls; push/pop around calls; copy on emission; include provenance in edge identity and deterministic ordering. Keep existing recursion protection.
- [x] Update the JSON golden; run `CONSOLE_DIR=/tmp/harvester-good/pkg/installer/console go test ./internal/installer/analyzer -count=1`; expected PASS. Check downstream renderer golden for any required deterministic ID update.
- [x] Commit `analyzer: retain navigation source call chains`.

### Task 2: Parse and explain counterexamples

**Files:** internal/installer/tlc/tlc.go; new internal/installer/tlc/report.go; internal/installer/tlc/tlc_test.go; TLC fixture outputs as needed.

**Interfaces:** Keeps `Run(dir string, f *model.Flow, jar string)` and `Explain(out string, f *model.Flow)` callers working using an optional variadic `Options`. `Options` contains `Verbose`, `SourceDir`, `Properties map[string]Property`; `Property` contains `Expectation`, `Why`, `Focus`. `Run` loads explain.json if present. `Explain` renders parsed states and model.Call chains.

- [x] Write failing tests for metadata/fallback, correct initial snapshot/deltas, final focus values including multiline sets, initial violations, unknown actions, loop/stutter, static outgoing edges, source chains and verbose raw evidence.
- [x] Run `go test ./internal/installer/tlc -count=1`; expected FAIL before implementation.
- [x] Separate classification/process execution from structured parsing and rendering. Keep tool errors raw and success unchanged. Strictly decode optional metadata and validate nonempty expectations. Never derive business intent from source.
- [x] Run `go test ./internal/installer/tlc -count=1`; expected PASS. Preserve existing trace/source substrings where compatible and remove tests that incorrectly require all atoms by default.
- [x] Commit `tlc: explain property failures and source paths`.

### Task 3: Wire CLI, built-in metadata and end-to-end coverage

**Files:** cmd/hformal/main.go; cmd/hformal/e2e_test.go; specs/embed.go; new specs/installer/explain.json; README.md; .pi/feat-readable-counterexamples/workspace.md.

**Interfaces:** `hformal check <spec-dir> [--src ROOT] [--verbose]`; load existing config to resolve SourceDir, then pass Options to TLC. Built-in extract copies the embedded metadata with existing specs.

- [x] Write failing e2e tests for metadata expectation/why plus call chain, focused default versus verbose, invalid metadata, missing metadata, and built-in metadata extraction.
- [x] Run focused `go test ./cmd/hformal -run 'TestReadable|TestReport|TestBuiltinMetadata' -count=1`; expected FAIL before implementation.
- [x] Add verbose flag and source-root propagation; embed installer metadata covering configured invariants; document schema, output, abstraction/static-call caveats. Update workspace and plan checkboxes.
- [x] Run focused CLI tests, then `CONSOLE_DIR=/tmp/harvester-good/pkg/installer/console go test ./... -count=1`; expected PASS.
- [x] Run good installer db990eb41 and bad installer 495c6a633 against temporary spec copies; expected good 0/no error, bad 2/ConfirmReachesInstall with Expected/Why/path/static evidence.
- [x] Review whole change separately, verify generated artifacts match initial worktree contents, commit `cli: expose readable property reports and verbose evidence`.

## Execution notes

User requested plan and immediate implementation; execute inline without another approval round. The todo skill is not installed in this harness; this plan's checkboxes and the execution ledger track tasks. Existing workspace is on feat/readable-counterexamples; do not create a new worktree or merge/push.
