# Readable counterexamples and source call chains

## Intent and approval

A reviewer must understand what the property expects, why the model violates it, which path reached the violation, and which Go handlers/helpers produced each transition. The user approved planning and inline implementation of this design in the conversation. Existing generated installer changes in the worktree must be preserved.

## Approach

Use one generic reporter, not per-component Go explainers or plugins. Each spec directory may supply `explain.json`, keyed by property name, with `expectation`, `why`, and `focus` (state-variable names). These describe the property, not stronger expected UI edges. `why` describes the failed condition; observed values appear separately, without a template language or AI-generated diagnosis. Missing metadata falls back to a generic explanation; malformed metadata is a tool error naming its file.

Alternatives considered: raw-output filtering alone does not explain the requirement; per-component Go implementations are unnecessary and do not serve external spec directories.

## Output contract

Default violation output contains Expected, Why it failed, Violation state, Counterexample path, and Model notes. Keep the existing `TLC: invariant ...`/deadlock/liveness status for scripts. Print focus variables (or panel/visiblePanels and tracked mutable state as fallback), and actual changes from the preceding state. Start at step 1. Every mapped action shows its handler -> helper -> navigation call chain and source positions. Missing mappings are labelled unavailable; never invent frames or a runtime stack.

`--verbose` additionally prints raw TLC output, including all atoms. Success/tool-error output and exit codes stay unchanged. CLI source positions are absolute.

Outgoing transitions at the violation state appear in a separate `Related outgoing transitions (static; not executed counterexample steps)` section, with symbolic guards and call chains. This supports code investigation beyond the failing state without claiming TLC executed it. Dynamic targets are labelled over-approximated. This is supporting evidence, not a unique-root-cause claim.

## Implementation boundaries

- Analyzer retains an ordered source call chain per edge through its existing AST traversal and recursion guard. Chains are copied at emission; different call paths must not be deduplicated together.
- Model adds optional `calls` entries containing a function label and source position.
- TLC parses states/steps before rendering; preserves multiline values and loop/stutter markers; handles initial-state violations and unknown actions; snapshots the initial state for correct deltas.
- CLI loads optional metadata, passes the analyzed source directory, exposes `--verbose`; built-in metadata is embedded.

Non-goals: runtime instrumentation, whole-program call graphs, arbitrary metadata execution, automatic fixes, source-diff blame, custom explainer interfaces, stronger expectations than the property.

## Validation

Tests cover nested/helper/closure chains, distinct callers of one nav site, no cross-handler chain leakage, metadata present/missing/invalid, focused state and actual deltas, multiline sets, initial violations, unknown actions, loop/stutter, static outgoing evidence, verbose output, and embedded metadata. Run fixture e2e checks plus good/known-bad installer sources in temporary spec directories to preserve existing generated artifacts.
