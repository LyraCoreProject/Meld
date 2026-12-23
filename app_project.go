package main

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"Meld/internal/config"
	"Meld/internal/wow"
)

// Projects (#48): a project folder, where the user's maps of it go, with the client folder it edits.
// Meld opens straight into a map; a project is needed only to edit a part of Azeroth.

// openRealmProject opens the launcher's project before the editor reads the recent list.
func (a *App) openRealmProject() {
	s := a.lyraSession
	if s == nil || s.projectFolder == "" {
		return
	}
	if !filepath.IsAbs(s.projectFolder) {
		log.Printf("Meld could not open the Realm project: %q is not an absolute path", s.projectFolder)
		return
	}
	p, err := config.ReadProjectFolder(s.projectFolder, "LyraCore Realm")
	if err == nil {
		p.ClientPath = a.cfg.WowPath
		err = config.WriteProjectFolder(p)
	}
	if err != nil {
		log.Printf("Meld could not open the Realm project: %v", err)
		return
	}
	s.project = &p
}

func sameClientData(first, second string) bool {
	a, errA := wow.ResolveDataDir(first)
	b, errB := wow.ResolveDataDir(second)
	return errA == nil && errB == nil && config.SamePath(a, b)
}

// ProjectList is the open project (nil for none) and the recent ones, newest first.
type ProjectList struct {
	Current *config.Project  `json:"current"`
	Recent  []config.Project `json:"recent"`
}

// Projects reports the open project and the recent list.
func (a *App) Projects() ProjectList {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	return a.projectListLocked()
}

func (a *App) projectListLocked() ProjectList {
	l := ProjectList{Recent: append([]config.Project{}, a.cfg.Projects...)}
	if s := a.lyraSession; s != nil && s.projectFolder != "" {
		if s.project != nil {
			c := *s.project
			l.Current = &c
		}
		return l
	}
	if a.cfg.ProjectPath != "" {
		if p := config.FindProject(a.cfg.Projects, a.cfg.ProjectPath); p != nil {
			c := *p
			l.Current = &c
		}
	}
	return l
}

// projectDir is the open project's folder, or "" for none: the folder the map dialogs start in.
func (a *App) projectDir() string {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if s := a.lyraSession; s != nil && s.projectFolder != "" {
		if s.project != nil {
			return s.project.Path
		}
		return ""
	}
	return a.cfg.ProjectPath
}

// BrowseProjectFolder lets the user pick (or make) a project folder. Returns "" if cancelled.
func (a *App) BrowseProjectFolder() (string, error) {
	return a.openDirectory(dialogOptions{
		Title:                "Select the project folder",
		DefaultDirectory:     a.projectDir(),
		CanCreateDirectories: true,
	})
}

// ProjectInFolder reads what a folder's project file says (its name and client folder), so picking
// a folder used before fills them in. A folder without one gets its own name and no client.
func (a *App) ProjectInFolder(dir string) (config.Project, error) {
	return config.ReadProjectFolder(dir)
}

// OpenProject opens the client at client and makes dir the open project, named name: the folder
// (made if needed) gets its project file and the project goes to the front of the recent list.
// The client is opened first, so a folder that isn't a client leaves the open project as it was.
func (a *App) OpenProject(name, dir, client string) (wow.Status, error) {
	dir, client, name = strings.TrimSpace(dir), strings.TrimSpace(client), strings.TrimSpace(name)
	if dir == "" {
		return a.wow.Status(), errors.New("choose a project folder")
	}
	if client == "" {
		return a.wow.Status(), errors.New("choose the client folder")
	}
	if name == "" {
		name = filepath.Base(filepath.Clean(dir))
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	s := a.lyraSession
	realmProject := s != nil && s.projectFolder != ""
	if realmProject && a.cfg.WowPath != "" {
		if !sameClientData(a.cfg.WowPath, client) {
			return a.wow.Status(), fmt.Errorf("this Realm uses the client at %s. Start Meld on its own to open a project for another client", a.cfg.WowPath)
		}
		client = a.cfg.WowPath
	}
	if err := a.wow.Open(client); err != nil {
		return a.wow.Status(), err
	}
	st := a.wow.Status()
	p := config.Project{Name: name, Path: dir, ClientPath: client}
	if err := config.WriteProjectFolder(p); err != nil {
		if realmProject && a.cfg.WowPath == "" {
			_ = a.wow.Open("")
			st = a.wow.Status()
		}
		return st, err
	}
	if realmProject {
		a.cfg.WowPath = client
		s.project = &p
		return st, nil
	}
	a.cfg.WowPath, a.cfg.ProjectPath = client, dir
	a.cfg.Projects = config.TouchProject(a.cfg.Projects, p)
	return st, config.Update(func(c *config.Config) error {
		c.WowPath, c.ProjectPath = client, dir
		c.Projects = config.TouchProject(c.Projects, p)
		return nil
	})
}

// CloseProject leaves the open project; the client stays loaded, and the project stays in the
// recent list.
func (a *App) CloseProject() error {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if s := a.lyraSession; s != nil && s.projectFolder != "" {
		s.project = nil
		return nil
	}
	a.cfg.ProjectPath = ""
	return config.Update(func(c *config.Config) error {
		c.ProjectPath = ""
		return nil
	})
}

// ForgetProject drops a project from the recent list (its folder and files stay); forgetting the
// open one closes it.
func (a *App) ForgetProject(dir string) error {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	s := a.lyraSession
	realmProject := s != nil && s.projectFolder != ""
	forget := func(c *config.Config) {
		c.Projects = config.ForgetProject(c.Projects, dir)
		if !realmProject && c.ProjectPath != "" && config.SamePath(c.ProjectPath, dir) {
			c.ProjectPath = ""
		}
	}
	forget(&a.cfg)
	return config.Update(func(c *config.Config) error {
		forget(c)
		return nil
	})
}

// projectClientChanged keeps the open project's client folder the one Preferences picks: its
// recent entry and its project file. Called under cfgMu with c the config being saved.
func projectClientChanged(c *config.Config, client string) {
	if c.ProjectPath == "" || client == "" {
		return
	}
	p := config.FindProject(c.Projects, c.ProjectPath)
	if p == nil || p.ClientPath == client {
		return
	}
	p.ClientPath = client
	_ = config.WriteProjectFolder(*p)
}
