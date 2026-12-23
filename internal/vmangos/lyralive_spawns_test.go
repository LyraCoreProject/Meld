package vmangos

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"Meld/internal/lyracore"
	"Meld/internal/stdb"
)

const (
	patrolEntry      = 5080100
	creatureEntry    = 5080101
	replacementEntry = 5080102
	doorEntry        = 5080103
	poolEntry        = 5080104
)

func (e *liveEditor) spawns(t *testing.T) []WorldSpawn {
	t.Helper()
	rows, err := ReadLyraSpawns(e.realm, e.data, "Azeroth", 32, 32, 1)
	liveCheck(t, err)
	return rows
}

func (e *liveEditor) find(t *testing.T, entry int, x float32) WorldSpawn {
	t.Helper()
	for _, s := range e.spawns(t) {
		if s.Entry == entry && s.X == x && s.GUID != 0 {
			return s
		}
	}
	t.Fatalf("no spawn of %d at region x=%v", entry, x)
	return WorldSpawn{}
}

func (e *liveEditor) save(t *testing.T, edit SpawnEdit) {
	t.Helper()
	res, err := ApplyLyraSpawnEdits(e.realm, e.data, "Azeroth", 32, 32, 1, []SpawnEdit{edit})
	liveCheck(t, err)
	if !res.Live || res.Added+res.Changed+res.Deleted != 1 {
		t.Fatalf("save: %+v", res)
	}
}

func (e *liveEditor) add(t *testing.T, kind string, entry int, x float32) WorldSpawn {
	t.Helper()
	s := WorldSpawn{Kind: kind, Entry: entry, X: x, Y: 10, Z: 70, RespawnSecs: 60, RespawnMaxSecs: 60}
	e.save(t, SpawnEdit{Spawn: s, Created: true})
	return e.find(t, entry, x)
}

func (e *liveEditor) move(t *testing.T, s WorldSpawn, x float32) WorldSpawn {
	t.Helper()
	moved := s
	moved.X = x
	e.save(t, SpawnEdit{Spawn: moved, Original: &s})
	got := e.find(t, s.Entry, x)
	if got.GUID != s.GUID {
		t.Fatalf("move changed guid %d to %d", s.GUID, got.GUID)
	}
	return got
}

func (e *liveEditor) region(t *testing.T) {
	s := e.find(t, patrolEntry, 50)
	if s.Name != "Patroller" || s.Model == "" || s.Y != 10 || s.Z != 60 || len(s.Waypoints) != 3 {
		t.Fatalf("region: %+v", s)
	}
}

func (e *liveEditor) creatureSpawn(t *testing.T) {
	if e.write {
		s := e.add(t, KindMonster, creatureEntry, 80)
		moved := e.move(t, s, 81)
		replacement := moved
		replacement.Entry = replacementEntry
		e.save(t, SpawnEdit{Spawn: replacement, Original: &moved})
		e.Replaced = s.GUID
		e.Spawn = e.find(t, replacementEntry, 81).GUID
		removed := e.add(t, KindMonster, creatureEntry, 82)
		e.Deleted = removed.GUID
		e.save(t, SpawnEdit{Spawn: removed, Deleted: true})
	}
	if got := e.find(t, replacementEntry, 81); got.GUID != e.Spawn {
		t.Fatalf("replacement: %+v", got)
	}
	for _, s := range e.spawns(t) {
		if s.GUID == e.Replaced || s.GUID == e.Deleted {
			t.Fatalf("deleted creature: %+v", s)
		}
	}
	guid := lyracore.CreatureGUID(e.Spawn)
	query := fmt.Sprintf("SELECT guid FROM game_world_entity WHERE guid = %d AND entry = %d AND y = -81", guid, replacementEntry)
	deadline := time.Now().Add(10 * time.Second)
	for {
		rows, err := e.realm.DB.Query(e.realm.Database, query)
		liveCheck(t, err)
		if len(rows.Rows) == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("creature never appeared: %s", query)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (e *liveEditor) patrol(t *testing.T) {
	s := e.find(t, patrolEntry, 50)
	if len(s.Waypoints) != 3 {
		t.Fatalf("patrol: %+v", s.Waypoints)
	}
	if e.write {
		moved := s
		moved.Waypoints = slices.Clone(s.Waypoints)
		moved.Waypoints[1].Y = 14
		e.save(t, SpawnEdit{Spawn: moved, Original: &s})
	}
	points := e.find(t, patrolEntry, 50).Waypoints
	if len(points) != 3 || points[1].Y != 14 || points[0].WaitMs != 1000 || points[2].WaitMs != 3000 || points[0].ScriptID != 41 || points[2].ScriptID != 43 {
		t.Fatalf("edited patrol: %+v", points)
	}
	for n := 1; n <= 3; n++ {
		e.row(t, fmt.Sprintf("SELECT * FROM game_creature_waypoint WHERE creature_guid = %d AND source_point = %d", lyracore.CreatureGUID(s.GUID), n), func(r *stdb.Row) bool {
			return r.Uint("wait_ms") == uint64(n*1000) && r.Uint("script_id") == uint64(40+n) && r.Float("orientation") == 1.5 && r.Float("wander_yd") == 2
		})
	}
}

func (e *liveEditor) gameobject(t *testing.T) {
	if e.write {
		s := e.add(t, KindObject, doorEntry, 90)
		e.Door = e.move(t, s, 91).GUID
		removed := e.add(t, KindObject, doorEntry, 92)
		e.DeletedDoor = removed.GUID
		e.save(t, SpawnEdit{Spawn: removed, Deleted: true})
	}
	if s := e.find(t, doorEntry, 91); s.GUID != e.Door || s.Model == "" {
		t.Fatalf("door: %+v", s)
	}
	for _, s := range e.spawns(t) {
		if s.GUID == e.DeletedDoor {
			t.Fatalf("deleted door: %+v", s)
		}
	}
}

func (e *liveEditor) pool(t *testing.T) {
	if e.write {
		e.move(t, e.find(t, poolEntry, 100), 101)
	}
	s := e.find(t, poolEntry, 101)
	e.row(t, fmt.Sprintf("SELECT * FROM game_gameobject WHERE guid = %d", lyracore.ObjectGUID(s.GUID)), func(r *stdb.Row) bool { return r.Uint("state") == 0 })
	e.row(t, "SELECT * FROM game_gameobject_pool_member WHERE point_id = 71", func(r *stdb.Row) bool { return r.Float("y") == -101 && r.Uint("pool_id") == 71 })
}

func (e *liveEditor) refused(t *testing.T) {
	if e.write {
		good := WorldSpawn{Kind: KindObject, Entry: doorEntry, X: 110, Y: 10, Z: 70}
		bad := good
		bad.Entry = 5080199
		_, err := ApplyLyraSpawnEdits(e.realm, e.data, "Azeroth", 32, 32, 1, []SpawnEdit{{Spawn: good, Created: true}, {Spawn: bad, Created: true}})
		if err == nil || !strings.Contains(err.Error(), "gameobject template 5080199 does not exist") {
			t.Fatalf("batch refusal: %v", err)
		}
	}
	for _, s := range e.spawns(t) {
		if s.Entry == doorEntry && s.X == 110 {
			t.Fatalf("partial batch: %+v", s)
		}
	}
}
