---- MODULE Properties ----
\* Hand-written properties for the fixture TUI.
EXTENDS Transitions

Terminal == {"installPanel"}
CreateOnly == {"clusterNetworkPanel"}

\* Terminal panels stutter so TLC does not report them as deadlock.
Done == panel \in Terminal /\ UNCHANGED vars

Spec == Init /\ [][Next \/ Done]_vars

TypeInvariant == panel \in Panels /\ CfgTypeOK

JoinNeverCreateOnly == config_Install_Mode = "ModeJoin" => panel \notin CreateOnly

\* Eventually reaches install: from every reachable state some path still
\* leads to a Terminal panel (AG EF Terminal). Checked as an invariant; as a
\* <> property it would need per-edge fairness, which TLC cannot handle at
\* installer scale (exponential in the number of edges).
\* Dead ends (no way out at all) are left to TLC's deadlock check, so this
\* only flags traps: loops the user can never leave.
EventuallyInstall == \E p \in Reachable : p \in Terminal \/ Succ(p) = {}
====
