---- MODULE Properties ----
\* Hand-written properties for the fixture TUI.
EXTENDS installer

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
ExpectedTitle == [p \in {"askCreatePanel"} |-> {"Choose installation mode"}]
ExpectedLabel == [p \in {"passwordPanel"} |-> {"Password"}]
ExpectedContent == [p \in {"bannerPanel"} |-> {"Installing Harvester"}]

\* Each expected text must still be in the source; text only added is fine.
Kept(E, A) == \A p \in DOMAIN E : p \in DOMAIN A /\ E[p] \subseteq A[p]
TitleKept == Kept(ExpectedTitle, PanelTitle)
LabelKept == Kept(ExpectedLabel, InputLabel)
ContentKept == Kept(ExpectedContent, PanelContent)

EventuallyInstall == \E p \in Reachable : p \in Terminal \/ Succ(p) = {}
====
