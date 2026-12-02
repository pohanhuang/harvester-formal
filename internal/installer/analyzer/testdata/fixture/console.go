// Fixture TUI for hformal tests. Parsed only, never built.
package console

import (
	"github.com/harvester/harvester/pkg/installer/config"
	"github.com/jroimartin/gocui"
)

const (
	askCreatePanel      = "askCreate"
	askRolePanel        = "askRole"
	clusterNetworkPanel = "clusterNetwork"
	passwordPanel       = "password"
	diskPanel           = "disk"
	installPanel        = "install"
)

func showNext(c *Console, names ...string) error { return nil }

func showRolePage(c *Console) error { return showNext(c, askRolePanel) }

func (c *Console) layoutInstall() error {
	initPanel := askCreatePanel
	if alreadyInstalled && c.config.Automatic {
		initPanel = installPanel
	}
	_ = initPanel
	return nil
}

func addAskCreatePanel(c *Console) error {
	askCreateV, err := widgets.NewSelect(c.Gui, askCreatePanel, "", nil)
	askCreateV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			if c.config.Install.Mode == config.ModeJoin {
				return showRolePage(c)
			}
			return showNext(c, clusterNetworkPanel)
		},
	}
	c.AddElement(askCreatePanel, askCreateV)
	return err
}

func addAskRolePanel(c *Console) error {
	roleV, err := widgets.NewSelect(c.Gui, askRolePanel, "", nil)
	roleV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			return showNext(c, passwordPanel) // E2E-ROLE-TARGET
		},
		gocui.KeyEsc: func(_ *gocui.Gui, _ *gocui.View) error {
			return showNext(c, askCreatePanel)
		},
	}
	c.AddElement(askRolePanel, roleV)
	return err
}

func addClusterNetworkPanel(c *Console) error {
	netV, err := widgets.NewInput(c.Gui, clusterNetworkPanel, "", false)
	next := func() error { return showNext(c, passwordPanel) }
	netV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error { return next() },
		gocui.KeyEsc: func(_ *gocui.Gui, _ *gocui.View) error {
			return showNext(c, askCreatePanel)
		},
	}
	c.AddElement(clusterNetworkPanel, netV)
	return err
}

func addPasswordPanel(c *Console) error {
	pwV, err := widgets.NewInput(c.Gui, passwordPanel, "", true)
	pwV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			pw, err := pwV.GetData()
			if err != nil {
				return err
			}
			if pw == "" {
				return nil
			}
			return showNext(c, diskPanel)
		},
		gocui.KeyEsc: func(_ *gocui.Gui, _ *gocui.View) error {
			switch c.config.Install.Mode {
			case config.ModeJoin:
				return showNext(c, askRolePanel)
			default:
				return showNext(c, clusterNetworkPanel)
			}
		},
	}
	c.AddElement(passwordPanel, pwV)
	return err
}

// The disk page is a confirm page: Enter only, no way back.
func addDiskPanel(c *Console) error {
	diskV, err := widgets.NewSelect(c.Gui, diskPanel, "", nil)
	diskV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		// E2E-REMOVE-START
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			return showNext(c, installPanel)
		},
		// E2E-REMOVE-END
	}
	c.AddElement(diskPanel, diskV)
	return err
}

func addInstallPanel(c *Console) error {
	installV := widgets.NewPanel(c.Gui, installPanel)
	c.AddElement(installPanel, installV)
	return nil
}

// Text fixtures live at the end so the line numbers above stay stable.
const (
	noteLabel   = "Password"
	bannerPanel = "banner"
)

func addTexts(c *Console) {
	askV, _ := widgets.NewSelect(c.Gui, askCreatePanel, "", nil)
	askV.PreShow = func() error {
		return c.setContentByName(titlePanel, "Choose installation mode")
	}
	pwV, _ := widgets.NewInput(c.Gui, passwordPanel, noteLabel, true)
	_ = pwV
	bannerV := widgets.NewPanel(c.Gui, bannerPanel)
	bannerV.SetContent("Installing Harvester")
}
