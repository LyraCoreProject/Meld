package vmangos

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"Meld/internal/lyracore"
	"Meld/internal/stdb"
)

// lyraJSON is lyraEdits' output as the reducer's argument.
func lyraJSON(t *testing.T, edits []Edit, states map[int]uint8) (string, Result) {
	t.Helper()
	ops, res, err := lyraEdits(edits, states)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ops)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), res
}

func TestLyraEditsAddChangeDelete(t *testing.T) {
	wolf := lyracore.PackCreatureGUID(299, 7)
	moved := Spawn{Kind: Creature, GUID: wolf, Entry: 299, Map: 0, X: 1, Y: 2, Z: 3, O: 0.5, RespawnMin: 120, MovementType: 1}
	orig := moved
	orig.X = 0
	edits := []Edit{
		{Spawn: moved, Original: &orig},
		{Spawn: Spawn{Kind: Creature, GUID: 1, Entry: 620, Map: 0, X: 4, Y: 5, Z: 6, RespawnMin: 300}, Created: true},
		{Spawn: Spawn{Kind: GameObject, GUID: 9, Entry: 1731, Map: 0}, Deleted: true},
		{Spawn: Spawn{Kind: GameObject, GUID: 10, Entry: 1731, Map: 0}, Created: true, Deleted: true},
		{Spawn: Spawn{Kind: GameObject, GUID: 11, Entry: 1732, Map: 0, O: 1}, Original: &Spawn{Kind: GameObject, GUID: 11, Entry: 1731}},
	}
	got, res := lyraJSON(t, edits, map[int]uint8{11: 0})
	if res.Added != 1 || res.Changed != 2 || res.Deleted != 1 || !res.Live || len(res.Skipped) != 0 {
		t.Fatalf("result %+v", res)
	}
	for _, want := range []string{
		`{"createCreature":{"entry":620,"placement":{"map_id":0,"x":4,"y":5,"z":6,"orientation":0,"movement_type":0,"respawn_secs":300,"rest":null}}}`,
		`{"deleteGameObject":17370383762768003081}`,
		`{"updateGameObject":{"fields":{"template_entry":1732,"map_id":0,"x":0,"y":0,"z":0,"orientation":1,"state":0,`,
		`{"updateCreature":{"guid":` + jsonUint(lyracore.CreatureGUID(wolf)) + `,"placement":{"map_id":0,"x":1,"y":2,"z":3,"orientation":0.5,"movement_type":1,"respawn_secs":120,"rest":null}}}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	if strings.Contains(got, "17370383762768003082") {
		t.Errorf("a spawn added and deleted again was sent: %s", got)
	}
}

func TestLyraEditsRecreateAnotherCreature(t *testing.T) {
	g := lyracore.PackCreatureGUID(299, 7)
	s := Spawn{Kind: Creature, GUID: g, Entry: 300, Path: []PathPoint{{X: 1}}}
	orig := Spawn{Kind: Creature, GUID: g, Entry: 299}
	got, res := lyraJSON(t, []Edit{{Spawn: s, Original: &orig}}, nil)
	del := strings.Index(got, `"deleteCreature":`+jsonUint(lyracore.CreatureGUID(g)))
	add := strings.Index(got, `"createCreature":{"entry":300`)
	if del < 0 || add < del || strings.Contains(got, "setCreatureWaypoints") {
		t.Fatalf("not a delete then a create without a patrol: %s", got)
	}
	if res.Changed != 1 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], "event links, formation, addon values") {
		t.Fatalf("result %+v", res)
	}
}

func TestLyraEditsPatrol(t *testing.T) {
	g := lyracore.PackCreatureGUID(299, 7)
	orig := Spawn{Kind: Creature, GUID: g, Entry: 299, MovementType: 2, Path: []PathPoint{{X: 1}}}
	s := orig
	s.Path = []PathPoint{{X: 1, WaitMs: 42, O: 1.5, WanderDistance: 3.25, ScriptID: 8, SourcePoint: 9}, {X: 2, Y: 3, Z: 4}}
	got, _ := lyraJSON(t, []Edit{{Spawn: s, Original: &orig}}, nil)
	want := `{"setCreatureWaypoints":{"guid":` + jsonUint(lyracore.CreatureGUID(g)) + `,"points":[{"wait_ms":42,"orientation":1.5,"wander_yd":3.25,"script_id":8,"source_point":9,"x":1,"y":0,"z":0},{"wait_ms":0,"orientation":0,"wander_yd":0,"script_id":0,"source_point":0,"x":2,"y":3,"z":4}]}}`
	if !strings.Contains(got, want) {
		t.Fatalf("missing %s in %s", want, got)
	}
	got, _ = lyraJSON(t, []Edit{{Spawn: orig, Original: &orig}}, nil)
	if strings.Contains(got, "setCreatureWaypoints") {
		t.Fatalf("an unchanged patrol was sent: %s", got)
	}
}

func TestLyraEditsImportedPatrol(t *testing.T) {
	g := lyracore.PackCreatureGUID(299, 7)
	guid := lyracore.CreatureGUID(g)
	row := func(id int) any {
		return map[string]any{"id": id, "creature_guid": guid, "x": id, "y": 1, "z": 2,
			"orientation": 1.25, "wander_yd": 2.5, "wait_ms": id * 100, "script_id": id + 10, "source_point": id + 20}
	}
	table := creatureTableForTest(t, row(3), row(1), row(2))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeLyraTable(t, w, table)
	}))
	defer server.Close()
	realm, err := lyracore.Open(lyracore.Settings{URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	for _, movement := range []int{0, 1, 2, 3} {
		spawns := []WorldSpawn{{GUID: g, Entry: 299, MovementType: movement}}
		if err := readLyraWaypoints(realm.DB, realm.Database, spawns, []uint64{guid}, 32, 32); err != nil {
			t.Fatal(err)
		}
		w := spawns[0]
		orig := serverSpawn(w, 0, 32, 32)
		w.X++
		got, _ := lyraJSON(t, []Edit{{Spawn: serverSpawn(w, 0, 32, 32), Original: &orig}}, nil)
		if !strings.Contains(got, `"movement_type":`+jsonUint(uint64(movement))+`,"respawn_secs":0,"rest":null`) || strings.Contains(got, "setCreatureWaypoints") {
			t.Fatalf("moving type %d changed the path or placement defaults: %s", movement, got)
		}
		// Delete the first point, move the second and insert a point before the last.
		w.Waypoints = []Waypoint{w.Waypoints[1], {}, w.Waypoints[2]}
		w.Waypoints[0].Y++
		got, _ = lyraJSON(t, []Edit{{Spawn: serverSpawn(w, 0, 32, 32), Original: &orig}}, nil)
		for _, want := range []string{
			`"wait_ms":200,"orientation":1.25,"wander_yd":2.5,"script_id":12,"source_point":22`,
			`"wait_ms":0,"orientation":0,"wander_yd":0,"script_id":0,"source_point":0`,
			`"wait_ms":300,"orientation":1.25,"wander_yd":2.5,"script_id":13,"source_point":23`,
		} {
			if !strings.Contains(got, want) {
				t.Fatalf("missing %s in %s", want, got)
			}
		}
	}
}

func TestLyraEditsCyclicWithoutPath(t *testing.T) {
	s := Spawn{Kind: Creature, GUID: 7, Entry: 299, MovementType: 3}
	old := s
	old.Entry = 300
	for _, edit := range []Edit{{Spawn: s, Created: true}, {Spawn: s, Original: &old}} {
		got, res := lyraJSON(t, []Edit{edit}, nil)
		if !strings.Contains(got, `"movement_type":0`) || !strings.Contains(strings.Join(res.Skipped, " "), "cyclic movement") {
			t.Fatalf("cyclic create without a path: %s, skipped %q", got, res.Skipped)
		}
	}
	got, res := lyraJSON(t, []Edit{{Spawn: s, Original: &s}}, nil)
	if !strings.Contains(got, `"movement_type":3`) || len(res.Skipped) != 0 {
		t.Fatalf("cyclic update: %s, skipped %q", got, res.Skipped)
	}
}

func TestLyraEditsNewPatrol(t *testing.T) {
	data := filepath.Join(chainClient(t), "Data")
	for _, scenario := range []string{"new", "replace", "cyclic copy", "cyclic replacement", "refused patrol", "ambiguous"} {
		t.Run(scenario, func(t *testing.T) {
			s := WorldSpawn{Kind: KindMonster, GUID: 7, Entry: 299, X: 10, Y: 20, Z: 30, MovementType: 2, RespawnSecs: 35, Waypoints: []Waypoint{{X: 5, WaitMs: 400, ScriptID: 80, SourcePoint: 17}}}
			cyclic := strings.HasPrefix(scenario, "cyclic")
			if cyclic {
				s.MovementType = 3
			}
			edit := SpawnEdit{Created: true, Spawn: s}
			if scenario == "replace" || scenario == "cyclic replacement" {
				old := s
				old.Entry = 300
				old.GUID = lyracore.PackCreatureGUID(300, 7)
				edit.Spawn.GUID = old.GUID
				edit.Created = false
				edit.Original = &old
			}
			place := lyraCreature(serverSpawn(s, 0, 32, 32), true)
			row := func(id uint32) any {
				return map[string]any{"guid": lyracore.CreatureGUID(lyracore.PackCreatureGUID(299, id)), "entry": 299, "instance_id": 0, "source_guid": 0, "map_id": 0,
					"x": place.X, "y": place.Y, "z": place.Z, "orientation": 0, "movement_type": 2, "respawn_secs": 35}
			}
			var calls []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				switch r.URL.Path {
				case "/v1/database/lyracore/sql":
					if !strings.HasPrefix(string(b), "SELECT * FROM game_creature_spawn WHERE entry = 299") {
						t.Errorf("unexpected query %s", b)
					}
					rows := []any{row(14000000)}
					if len(calls) > 0 {
						rows = append(rows, row(14000001))
						if scenario == "ambiguous" {
							rows = append(rows, row(14000002))
						}
					}
					writeLyraTable(t, w, creatureTableForTest(t, rows...))
				case "/v1/database/lyracore/call/operator_apply_spawn_edits":
					calls = append(calls, string(b))
					if len(calls) == 2 && scenario == "refused patrol" {
						http.Error(w, "bad facing", 530)
					}
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer server.Close()
			realm, err := lyracore.Open(lyracore.Settings{URL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			res, err := ApplyLyraSpawnEdits(realm, data, "", 32, 32, 1, []SpawnEdit{edit})
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "ambiguous" {
				if len(calls) != 1 || res.PatrolError == "" || len(res.PatrolGUIDs) != 0 {
					t.Fatalf("ambiguous create: calls %v, result %+v", calls, res)
				}
				return
			}
			guid := lyracore.PackCreatureGUID(299, 14000001)
			if len(calls) != 2 || !strings.Contains(calls[0], `"createCreature"`) || strings.Contains(calls[0], "setCreatureWaypoints") ||
				!strings.HasPrefix(calls[1], `[[{"setCreatureWaypoints":{"guid":`+jsonUint(lyracore.CreatureGUID(guid))+`,"points":[{"wait_ms":400,"orientation":0,"wander_yd":0,"script_id":80,"source_point":17,`) {
				t.Fatalf("calls %v, result %+v", calls, res)
			}
			if cyclic && (!strings.Contains(calls[0], `"movement_type":2`) || !strings.Contains(strings.Join(res.Skipped, " "), "cyclic movement")) {
				t.Fatalf("cyclic create with a path: %s, skipped %q", calls[0], res.Skipped)
			}
			if scenario == "refused patrol" {
				if len(res.PatrolGUIDs) != 1 || res.PatrolGUIDs[0] != guid || !strings.Contains(res.PatrolError, "bad facing") {
					t.Fatalf("missing retry details: %+v", res)
				}
			} else if res.PatrolError != "" {
				t.Fatal(res.PatrolError)
			}
		})
	}
}

func TestLyraEditsRefusedBatch(t *testing.T) {
	data := filepath.Join(chainClient(t), "Data")
	edits := []SpawnEdit{{Spawn: WorldSpawn{Kind: KindMonster, GUID: 7, Entry: 299}}, {Spawn: WorldSpawn{Kind: KindObject, GUID: 8}, Deleted: true}}
	for _, status := range []int{530, 400} {
		var calls int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), "updateCreature") || !strings.Contains(string(b), "deleteGameObject") {
				t.Errorf("not the full batch: %s", b)
			}
			http.Error(w, "spawn edit 1: object belongs to a pool", status)
		}))
		realm, err := lyracore.Open(lyracore.Settings{URL: server.URL})
		if err != nil {
			t.Fatal(err)
		}
		_, err = ApplyLyraSpawnEdits(realm, data, "", 32, 32, 1, edits)
		server.Close()
		if calls != 1 || err == nil || !strings.Contains(err.Error(), "object belongs to a pool") {
			t.Fatalf("status %d: calls %d, error %v", status, calls, err)
		}
		var response *stdb.HTTPError
		if !errors.As(err, &response) || response.StatusCode != status {
			t.Fatalf("the app must be able to distinguish a refusal from a lost reply: %v", err)
		}
		if status == 400 && !strings.Contains(err.Error(), "matching versions") {
			t.Fatalf("no version hint: %v", err)
		}
	}
}

func TestLyraEditsReportUnsupportedFields(t *testing.T) {
	orig := Spawn{Kind: Creature, GUID: 5, Entry: 299, Scale: 1}
	s := orig
	s.Scale, s.Equipment, s.Pool = 2, 4, 3
	_, res := lyraJSON(t, []Edit{{Spawn: s, Original: &orig}}, nil)
	if len(res.Skipped) != 3 {
		t.Fatalf("skipped %q", res.Skipped)
	}
}

func TestLyraEditsReportLostValuesOfNewSpawns(t *testing.T) {
	brushed := Spawn{Kind: Creature, GUID: 1 << 48, Entry: 299, MovementType: 1, WanderDistance: 12}
	usual := brushed
	usual.WanderDistance = lyraWanderYD
	chest := Spawn{Kind: GameObject, GUID: 1 << 48, Entry: 1731, RespawnMin: 60, RespawnMax: 90}
	for _, c := range []struct {
		spawn Spawn
		want  string
	}{{brushed, "wander distance"}, {usual, ""}, {chest, "respawn time"}} {
		_, res := lyraJSON(t, []Edit{{Spawn: c.spawn, Original: &c.spawn, Created: true}}, nil)
		if c.want == "" && len(res.Skipped) != 0 || c.want != "" && (len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], c.want)) {
			t.Errorf("want %q, skipped %q", c.want, res.Skipped)
		}
	}
}

func TestLyraEditsRefuseOverOneCall(t *testing.T) {
	var edits []Edit
	for i := range lyraMaxEdits + 1 {
		edits = append(edits, Edit{Spawn: Spawn{Kind: GameObject, GUID: i + 1, Entry: 1}, Deleted: true})
	}
	if _, _, err := lyraEdits(edits, nil); err == nil {
		t.Fatal("a save over the realm's limit was split or sent")
	}
}

func jsonUint(v uint64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestLyraEditsRespawn(t *testing.T) {
	orig := Spawn{Kind: Creature, GUID: 7, Entry: 100, RespawnMin: 30, RespawnMax: 90}
	s := orig
	s.X = 12
	got, res := lyraJSON(t, []Edit{{Spawn: s, Original: &orig}}, nil)
	if !strings.Contains(got, `"respawn_secs":30,"rest":null`) || len(res.Skipped) != 0 {
		t.Fatalf("moving a creature with a range: %s %+v", got, res)
	}
	s.RespawnMin, s.RespawnMax = 15, 60
	got, res = lyraJSON(t, []Edit{{Spawn: s, Original: &orig}}, nil)
	if !strings.Contains(got, `"respawn_secs":30,"rest":null`) || !strings.Contains(strings.Join(res.Skipped, " "), "respawn range") {
		t.Fatalf("must preserve and report an unsupported range: %s %+v", got, res)
	}
	s.RespawnMax, orig.RespawnMax = 0, 0
	got, res = lyraJSON(t, []Edit{{Spawn: s, Original: &orig}}, nil)
	if !strings.Contains(got, `"respawn_secs":15,"rest":null`) || len(res.Skipped) != 0 {
		t.Fatalf("fixed delay: %s %+v", got, res)
	}
	s.RespawnMin, s.RespawnMax = 0, 60
	got, res = lyraJSON(t, []Edit{{Spawn: s, Original: &s, Created: true}}, nil)
	if !strings.Contains(got, `"respawn_secs":0,"rest":null`) || !strings.Contains(strings.Join(res.Skipped, " "), "copied respawn range") {
		t.Fatalf("copied range with a zero minimum: %s %+v", got, res)
	}
	s.Kind, orig.Kind = GameObject, GameObject
	got, res = lyraJSON(t, []Edit{{Spawn: s, Original: &orig}}, nil)
	if strings.Contains(got, "respawn") || !strings.Contains(strings.Join(res.Skipped, " "), "game object respawn time") {
		t.Fatalf("unsupported object delay: %s %+v", got, res)
	}
}

func TestLyraEditsTemporaryGUID(t *testing.T) {
	s := Spawn{Kind: Creature, GUID: 1 << 48, Entry: 100}
	if _, _, err := lyraEdits([]Edit{{Spawn: s}}, nil); err == nil {
		t.Fatal("a temporary guid must never address a Realm row")
	}
	if _, res := lyraJSON(t, []Edit{{Spawn: s, Created: true}}, nil); res.Added != 1 {
		t.Fatalf("expected a create: %+v", res)
	}
}
