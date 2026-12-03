// Fixture TUI for state-update model-checking tests. Parsed only, never built.
package console

import (
	"x/config"
	"github.com/jroimartin/gocui"
)

const (
	askCreatePanel = "askCreate"
	createPanel    = "create"
	askRolePanel   = "askRole"
	diskPanel      = "disk"
	dataDiskPanel  = "dataDisk"
	installPanel   = "install"
)

func showNext(c *Console, names ...string) error { return nil }

func (c *Console) layoutInstall() error {
	initPanel := askCreatePanel
	_ = initPanel
	return nil
}

func addAskCreatePanel(c *Console) error {
	askV, err := widgets.NewSelect(c.Gui, askCreatePanel, "", nil)
	askV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			selected, _ := askV.GetData()
			c.config.Install.Mode = selected
			installModeOnly = false
			if selected == config.ModeInstall {
				installModeOnly = true
			}
			askV.Close()
			switch selected {
			case config.ModeCreate:
				c.config.Install.Role = config.RoleDefault
				return showNext(c, createPanel)
			case config.ModeJoin:
				return showNext(c, askRolePanel)
			case config.ModeInstall:
				return showNext(c, diskPanel)
			}
			return nil
		},
	}
	c.AddElement(askCreatePanel, askV)
	return err
}

func addCreatePanel(c *Console) error {
	createV, err := widgets.NewPanel(c.Gui, createPanel)
	createV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEsc: func(_ *gocui.Gui, _ *gocui.View) error {
			createV.Close()
			return showNext(c, askCreatePanel)
		},
	}
	c.AddElement(createPanel, createV)
	return err
}

func addAskRolePanel(c *Console) error {
	roleV, err := widgets.NewSelect(c.Gui, askRolePanel, "", nil)
	roleV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			selected, _ := roleV.GetData()
			c.config.Install.Role = selected
			roleV.Close()
			if selected == config.RoleWitness {
				return showNext(c, diskPanel) // STATE-SWITCH-WITNESS
			}
			return showNext(c, diskPanel)
		},
		gocui.KeyEsc: func(_ *gocui.Gui, _ *gocui.View) error {
			roleV.Close()
			return showNext(c, askCreatePanel)
		},
	}
	c.AddElement(askRolePanel, roleV)
	return err
}

func addDiskPanel(c *Console) error {
	diskV, err := widgets.NewSelect(c.Gui, diskPanel, "", nil)
	diskV.KeyBindings = map[gocui.Key]func(*gocui.Gui, *gocui.View) error{
		gocui.KeyEnter: func(_ *gocui.Gui, _ *gocui.View) error {
			diskV.Close()
			return showNext(c, installPanel)
		},
		gocui.KeyEsc: func(_ *gocui.Gui, _ *gocui.View) error {
			diskV.Close()
			return showNext(c, askRolePanel)
		},
	}
	c.AddElement(diskPanel, diskV)
	return err
}

func addInstallPanel(c *Console) error {
	installV := widgets.NewPanel(c.Gui, installPanel)
	c.AddElement(installPanel, installV)
	return nil
}
