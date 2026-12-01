---- MODULE Properties ----
\* Hand-written properties for the fixture TUI.
EXTENDS Transitions

Terminal == {"installPanel"}
CreateOnly == {"clusterNetworkPanel"}

\* Terminal panels stutter so TLC does not report them as deadlock.
Done == panel \in Terminal /\ UNCHANGED vars

Spec == Init /\ [][Next \/ Done]_vars /\ Fairness

TypeInvariant == panel \in Panels /\ CfgTypeOK

JoinNeverCreateOnly == config_Install_Mode = "ModeJoin" => panel \notin CreateOnly

EventuallyInstall == <>(panel \in Terminal)
====
