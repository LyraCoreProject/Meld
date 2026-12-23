package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"Meld/internal/config"
	"Meld/internal/mpq"
	"Meld/internal/vmangos"
)

func realmProjectClient(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	data := filepath.Join(root, "Data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "base.MPQ"), mpq.Write([]mpq.File{{Name: "base", Data: []byte("base")}}), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func realmProjectSetup(t *testing.T) (string, config.Project, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv(envLyraURL, "http://127.0.0.1:1")
	t.Setenv(envWowPath, "")
	project := filepath.Join(dir, "realm")
	t.Setenv(envLyraProject, project)
	saved := config.Project{Name: "Saved", Path: filepath.Join(dir, "saved"), ClientPath: realmProjectClient(t)}
	if err := config.WriteProjectFolder(saved); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(config.Config{WowPath: saved.ClientPath, ProjectPath: saved.Path, Projects: []config.Project{saved}}); err != nil {
		t.Fatal(err)
	}
	return project, saved, filepath.Join(dir, "Meld", "config.json")
}

func newRealmProjectTestApp(t *testing.T) *App {
	t.Helper()
	a := NewApp()
	t.Cleanup(func() {
		_ = a.wow.Open("")
		vmangos.SetClientReader(nil)
	})
	return a
}

func projectTestRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRealmProjectSession(t *testing.T) {
	dir, saved, cfgFile := realmProjectSetup(t)
	client := realmProjectClient(t)
	t.Setenv(envWowPath, client)
	before := projectTestRead(t, cfgFile)
	savedFile := filepath.Join(saved.Path, config.ProjectFileName)
	savedBefore := projectTestRead(t, savedFile)

	a := newRealmProjectTestApp(t)
	first := config.Project{Name: "LyraCore Realm", Path: dir, ClientPath: client}
	if p, err := config.ReadProjectFolder(dir); err != nil || p != first {
		t.Fatalf("new Realm project: %+v, %v", p, err)
	}
	list := a.Projects()
	if list.Current == nil || *list.Current != first || !reflect.DeepEqual(list.Recent, []config.Project{saved}) {
		t.Fatalf("project list: %+v", list)
	}
	first.Name = filepath.Base(dir)
	if err := config.WriteProjectFolder(first); err != nil {
		t.Fatal(err)
	}
	a = newRealmProjectTestApp(t)
	if p := a.Projects().Current; p == nil || *p != first {
		t.Fatalf("restart did not keep project name: %+v", p)
	}

	same := filepath.Join(t.TempDir(), "same")
	st, err := a.OpenProject("Same client", same, filepath.Join(client, "Data"))
	if err != nil || !st.Loaded || st.Path != client || a.projectDir() != same {
		t.Fatalf("same client open: %+v, %v, %s", st, err, a.projectDir())
	}
	if p, err := config.ReadProjectFolder(same); err != nil || p.ClientPath != client {
		t.Fatalf("same-client project file: %+v, %v", p, err)
	}
	sessionFile := filepath.Join(same, config.ProjectFileName)
	sessionBefore := projectTestRead(t, sessionFile)
	if got, err := a.OpenProject("Other client", saved.Path, saved.ClientPath); err == nil || !strings.Contains(err.Error(), client) || got != st || a.projectDir() != same {
		t.Fatalf("other client open: %+v, %v, %s", got, err, a.projectDir())
	}
	for _, path := range []string{"", saved.ClientPath} {
		if got, err := a.SetWowPath(path); err == nil || !strings.Contains(err.Error(), "lyracore config set client-data PATH") || got != st {
			t.Fatalf("set locked client: %+v, %v", got, err)
		}
	}
	if err := a.CloseProject(); err != nil || a.Projects().Current != nil || a.projectDir() != "" {
		t.Fatalf("close Realm project: %v, %+v", err, a.Projects())
	}
	for path, want := range map[string][]byte{cfgFile: before, savedFile: savedBefore, sessionFile: sessionBefore} {
		if !bytes.Equal(projectTestRead(t, path), want) {
			t.Fatalf("changed %s", path)
		}
	}
}

func TestRealmProjectClientChoice(t *testing.T) {
	dir, saved, cfgFile := realmProjectSetup(t)
	savedFile := filepath.Join(saved.Path, config.ProjectFileName)
	before := projectTestRead(t, savedFile)
	newClient := realmProjectClient(t)
	a := newRealmProjectTestApp(t)
	if _, err := a.SetWowPath(newClient); err != nil {
		t.Fatal(err)
	}
	p, err := config.ReadProjectFolder(dir)
	if err != nil || p.ClientPath != newClient || a.Projects().Current.ClientPath != newClient {
		t.Fatalf("Realm project did not follow preferences: %+v, %v", p, err)
	}
	c := config.Load()
	if c.WowPath != newClient || c.ProjectPath != saved.Path || !reflect.DeepEqual(c.Projects, []config.Project{saved}) || !bytes.Equal(projectTestRead(t, savedFile), before) {
		t.Fatalf("preferences changed the saved project: %+v", c)
	}
	if err := a.ForgetProject(saved.Path); err != nil || len(a.Projects().Recent) != 0 || a.projectDir() != dir || config.Load().ProjectPath != saved.Path {
		t.Fatalf("forget changed more than the recents: %v", err)
	}

	// With no configured client, opening a project supplies one for this session only.
	if err := config.Save(config.Config{}); err != nil {
		t.Fatal(err)
	}
	configBefore := projectTestRead(t, cfgFile)
	a = newRealmProjectTestApp(t)
	if _, err := a.OpenProject("Picked", t.TempDir(), newClient); err != nil {
		t.Fatal(err)
	}
	if a.cfg.WowPath != newClient || !bytes.Equal(projectTestRead(t, cfgFile), configBefore) {
		t.Fatal("opening a project did not set a session-only client")
	}
}

func TestRealmProjectInvalidAndLegacy(t *testing.T) {
	dir, saved, _ := realmProjectSetup(t)
	file := filepath.Join(dir, config.ProjectFileName)
	broken := []byte("{")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	a := newRealmProjectTestApp(t)
	if a.Projects().Current != nil || a.projectDir() != "" || !bytes.Equal(projectTestRead(t, file), broken) {
		t.Fatal("an invalid Realm project was overwritten or replaced by the saved project")
	}
	for _, missing := range []string{envLyraURL, envLyraProject} {
		t.Run(missing, func(t *testing.T) {
			t.Setenv(missing, "")
			a := newRealmProjectTestApp(t)
			if current := a.Projects().Current; current == nil || *current != saved || a.projectDir() != saved.Path {
				t.Fatalf("legacy project: %+v", current)
			}
			client := realmProjectClient(t)
			if _, err := a.SetWowPath(client); err != nil {
				t.Fatal(err)
			}
			p, err := config.ReadProjectFolder(saved.Path)
			if err != nil || p.ClientPath != client {
				t.Fatalf("legacy preferences did not update saved project: %+v, %v", p, err)
			}
			if err := config.Save(config.Config{WowPath: saved.ClientPath, ProjectPath: saved.Path, Projects: []config.Project{saved}}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
