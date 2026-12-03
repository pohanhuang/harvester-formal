---- MODULE Properties ----
EXTENDS installer

Terminal == {"installPanel"}
CreateOnly == {"createPanel"}
DiskPagePanels == {"diskPanel", "dataDiskPanel"}

Done == panel \in Terminal /\ UNCHANGED vars
Spec == Init /\ [][Next \/ Done]_vars

TypeInvariant == panel \in Panels /\ CfgTypeOK
WitnessDiskPage ==
    config_Install_Role = "RoleWitness" /\
    visiblePanels \cap DiskPagePanels # {} =>
        visiblePanels \cap DiskPagePanels = {"diskPanel"}
InstallOnlyNeverCreateOnly ==
    installModeOnly => visiblePanels \cap CreateOnly = {}
====
