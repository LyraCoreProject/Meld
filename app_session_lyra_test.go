package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"Meld/internal/session"
	"Meld/internal/vmangos"
)

// TestLyraSessionLive: a shared session itself sends the Realm nothing. The host saves the guests'
// edits, as the Operator, and a Meld without the Operator's token saves nothing. LyraCore's
// native-host/editor.py owns the Realm, the fixtures and the client folder.
func TestLyraSessionLive(t *testing.T) {
	address, client := os.Getenv("LYRA_URL"), os.Getenv(envWowPath)
	if os.Getenv("LYRA_THROWAWAY") != "1" || address == "" || client == "" {
		t.Skip("requires LYRA_THROWAWAY=1, LYRA_URL, LYRA_DATABASE, LYRA_TOKEN_FILE and MELD_WOW_PATH")
	}
	realm, err := url.Parse(address)
	if err != nil || realm.Port() == "3000" {
		t.Fatal("invalid Realm URL or protected port 3000")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	token, err := os.ReadFile(os.Getenv("LYRA_TOKEN_FILE"))
	check(err)
	operator := "Bearer " + strings.TrimSpace(string(token))

	// The Realm's port, with a record of the token of each request.
	var mu sync.Mutex
	var sent []string
	forward := httputil.NewSingleHostReverseProxy(realm)
	port := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.Header.Get("Authorization"))
		mu.Unlock()
		forward.ServeHTTP(w, r)
	}))
	defer port.Close()
	requests := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := sent
		sent = nil
		return out
	}

	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	meld := func(tokenFile string) *App {
		a := &App{lyraSession: &lyraSession{url: port.URL, database: os.Getenv("LYRA_DATABASE"), tokenFile: tokenFile}}
		a.cfg.WowPath = client
		return a
	}
	host := meld(os.Getenv("LYRA_TOKEN_FILE"))
	sessionBind = "127.0.0.1"
	t.Cleanup(func() { sessionBind = "" })
	hosted, err := host.HostSession(freePort(t), "Ann")
	check(err)
	defer host.LeaveSession()

	// The guest knows no Realm. It gets its own edit back in the host's order, as every member does.
	ordered := make(chan session.Message, 8)
	guest, err := session.Join(context.Background(), "127.0.0.1:"+strconv.Itoa(hosted.Port), hosted.Code, "Bob",
		func(m session.Message) { ordered <- m }, nil)
	check(err)
	defer guest.Leave()
	const entry, x = 5080101, 90
	edit, err := json.Marshal([]vmangos.SpawnEdit{{Created: true, Spawn: vmangos.WorldSpawn{
		Kind: vmangos.KindMonster, Entry: entry, X: x, Y: 10, Z: 70, RespawnSecs: 60, RespawnMaxSecs: 60}}})
	check(err)
	check(guest.Send(0, "spawns", edit))
	var edits []vmangos.SpawnEdit
	for timeout := time.After(5 * time.Second); edits == nil; {
		select {
		case m := <-ordered:
			if m.Kind == "spawns" {
				check(json.Unmarshal(m.Data, &edits))
			}
		case <-timeout:
			t.Fatal("the guest's edit did not come back")
		}
	}
	if got := requests(); len(got) != 0 {
		t.Fatalf("hosting, joining and editing sent the Realm %d requests", len(got))
	}

	spawned := func() (n int) {
		t.Helper()
		rows, err := host.LoadSpawns("Azeroth", 32, 32, 1)
		check(err)
		for _, s := range rows {
			if s.Entry == entry && s.X == x {
				n++
			}
		}
		return n
	}
	other := filepath.Join(t.TempDir(), "token")
	check(os.WriteFile(other, []byte(os.Getenv("LYRA_STRANGER_TOKEN")), 0o600))
	for name, file := range map[string]string{"no token": "", "another token": other} {
		res, err := meld(file).ApplySpawnEdits("Azeroth", 32, 32, 1, edits)
		check(err)
		if !strings.Contains(res.SpawnRefused, "Only the Operator") {
			t.Fatalf("a save with %s: %+v", name, res)
		}
		for _, got := range requests() {
			if got == operator {
				t.Fatalf("a save with %s sent the Operator's token", name)
			}
		}
	}
	if n := spawned(); n != 0 {
		t.Fatalf("a refused save left %d spawns", n)
	}

	requests()
	res, err := host.ApplySpawnEdits("Azeroth", 32, 32, 1, edits)
	check(err)
	if !res.Live || res.SpawnRefused != "" || res.Added != 1 {
		t.Fatalf("the host's save: %+v", res)
	}
	saved := requests()
	if len(saved) == 0 {
		t.Fatal("the save sent the Realm nothing")
	}
	for _, got := range saved {
		if got != operator {
			t.Fatal("the host's save sent a request without the Operator's token")
		}
	}
	if n := spawned(); n != 1 {
		t.Fatalf("the host's save left %d spawns", n)
	}
}
