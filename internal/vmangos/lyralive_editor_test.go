package vmangos

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"Meld/internal/lyracore"
	"Meld/internal/mpq"
	"Meld/internal/stdb"
)

// LyraCore's native-host/editor.py owns the Realm, the fixtures and the kill between phases.
type liveState struct {
	Item, Creature, Copy, Spell                 int
	Spawn, Replaced, Deleted, Door, DeletedDoor int
}

type liveEditor struct {
	realm *lyracore.Realm
	data  string
	write bool
	liveState
}

func TestLyraEditorLive(t *testing.T) {
	address, db, file := strings.TrimSpace(os.Getenv("LYRA_URL")), strings.TrimSpace(os.Getenv("LYRA_DATABASE")), strings.TrimSpace(os.Getenv("LYRA_TOKEN_FILE"))
	if os.Getenv("LYRA_THROWAWAY") != "1" || address == "" || db == "" || file == "" {
		t.Skip("requires LYRA_THROWAWAY=1, LYRA_URL, LYRA_DATABASE and LYRA_TOKEN_FILE")
	}
	endpoint, err := url.Parse(address)
	if err != nil || endpoint.Port() == "3000" {
		t.Fatal("invalid Realm URL or protected port 3000")
	}
	phase, path := os.Getenv("LYRA_PHASE"), os.Getenv("LYRA_STATE")
	if (phase != "write" && phase != "read") || path == "" {
		t.Fatal("set LYRA_PHASE to write or read and LYRA_STATE to the state file")
	}
	token, err := os.ReadFile(file)
	liveCheck(t, err)
	realm, err := lyracore.Open(lyracore.Settings{URL: address, Database: db, Token: string(token)})
	liveCheck(t, err)
	e := liveEditor{realm: realm, data: liveClient(t), write: phase == "write"}
	if !e.write {
		data, err := os.ReadFile(path)
		liveCheck(t, err)
		liveCheck(t, json.Unmarshal(data, &e.liveState))
	}
	t.Run("region", e.region)
	t.Run("creature-spawn", e.creatureSpawn)
	t.Run("patrol", e.patrol)
	t.Run("gameobject", e.gameobject)
	t.Run("pool", e.pool)
	t.Run("refused-batch", e.refused)
	t.Run("item", e.item)
	t.Run("vendor", e.vendor)
	t.Run("creature-template", e.creature)
	t.Run("creature-spells", e.creatureSpells)
	t.Run("loot", e.loot)
	t.Run("teleport", e.teleport)
	t.Run("spell", e.spell)
	if e.write && !t.Failed() {
		data, err := json.Marshal(e.liveState)
		liveCheck(t, err)
		liveCheck(t, os.WriteFile(path, data, 0600))
	}
}

func liveCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func liveClient(t *testing.T) string {
	data := t.TempDir()
	var files []mpq.File
	add := func(name string, width int, rows ...[]any) {
		files = append(files, mpq.File{Name: "DBFilesClient\\" + name + ".dbc", Data: testDBC(t, width, rows...).data})
	}
	add("Map", 2, []any{0, "Azeroth"})
	add("CreatureDisplayInfo", 9, []any{100, 1}, []any{200, 1})
	add("CreatureModelData", 3, []any{1, 0, "Creature\\Test\\Test.mdx"})
	add("GameObjectDisplayInfo", 3, []any{300, "Door.wmo"})
	add("Spell", 173, []any{133})
	add("SpellIcon", 2, []any{1, "Interface\\Icons\\Test"})
	add("SpellCastTimes", 4)
	add("SpellRange", 22)
	add("SpellDuration", 4)
	add("SpellRadius", 4)
	add("SpellVisual", 16)
	liveCheck(t, os.WriteFile(filepath.Join(data, "base.MPQ"), mpq.Write(files), 0600))
	return data
}

func (e *liveEditor) row(t *testing.T, query string, check func(*stdb.Row) bool) {
	t.Helper()
	rows, err := e.realm.DB.Query(e.realm.Database, query)
	liveCheck(t, err)
	if len(rows.Rows) != 1 {
		t.Fatalf("%s: got %d rows", query, len(rows.Rows))
	}
	liveCheck(t, rows.Each(func(r *stdb.Row) error {
		if !check(r) {
			return fmt.Errorf("%s: unexpected row %s", query, rows.Rows[0])
		}
		return r.Err
	}))
}

func (e *liveEditor) item(t *testing.T) {
	if e.write {
		id, err := CreateLyraItem(e.realm, 0, "Test item")
		liveCheck(t, err)
		e.Item = id
		_, err = SaveLyraItem(e.realm, id, map[string]string{"name": "Edited item", "stat_value2": "12"})
		liveCheck(t, err)
	}
	item, err := ReadLyraItemTemplate(e.realm, e.Item)
	liveCheck(t, err)
	if item.Values["name"] != "Edited item" || item.Values["stat_value2"] != "12" {
		t.Fatalf("item %d: %v", e.Item, item.Values)
	}
}

func (e *liveEditor) vendor(t *testing.T) {
	if e.write {
		_, err := SaveLyraVendor(e.realm, patrolEntry, []VendorItem{{Item: 25, MaxCount: 3, Condition: 71}})
		liveCheck(t, err)
	}
	v, err := ReadLyraVendor(e.realm, patrolEntry)
	liveCheck(t, err)
	if len(v.Items) != 1 || v.Items[0].Item != 25 || v.Items[0].MaxCount != 3 || v.Items[0].Condition != 71 {
		t.Fatalf("offers: %+v", v.Items)
	}
}

func (e *liveEditor) creature(t *testing.T) {
	spells := []CreatureSpell{{Spell: 133}, {Spell: 8690}}
	if e.write {
		id, err := CreateLyraCreature(e.realm, 0, "Test creature")
		liveCheck(t, err)
		e.Creature = id
		_, err = SaveLyraCreature(e.realm, e.data, id, map[string]string{
			"name": "Test captain", "npc_flags": "129", "display_id1": "100", "display_scale1": "1.5", "display_probability1": "1",
			"display_id2": "200", "display_scale2": "2", "display_probability2": "3", "display_total_probability": "4",
		})
		liveCheck(t, err)
		_, err = SaveLyraCreatureSpells(e.realm, id, spells)
		liveCheck(t, err)
		e.Copy, err = CreateLyraCreature(e.realm, id, "Test copy")
		liveCheck(t, err)
		_, err = SaveLyraCreatureSpells(e.realm, id, nil)
		liveCheck(t, err)
		e.add(t, KindNPC, id, 120)
	}
	for id, name := range map[int]string{e.Creature: "Test captain", e.Copy: "Test copy"} {
		rec, err := ReadLyraCreature(e.realm, id)
		liveCheck(t, err)
		v := rec.Values
		if v["name"] != name || v["npc_flags"] != "129" || v["display_id1"] != "100" || v["display_scale1"] != "1.5" || v["display_id2"] != "200" || v["display_scale2"] != "2" {
			t.Fatalf("creature %d: %v", id, v)
		}
		list, err := ReadLyraCreatureSpells(e.realm, id)
		liveCheck(t, err)
		if list.Unavailable != "" || (id == e.Copy && !reflect.DeepEqual(list.Spells, spells)) || (id == e.Creature && len(list.Spells) != 0) {
			t.Fatalf("creature %d spells: %+v", id, list)
		}
	}
	if s := e.find(t, e.Creature, 120); s.Name != "Test captain" {
		t.Fatalf("spawn: %+v", s)
	}
}

func (e *liveEditor) creatureSpells(t *testing.T) {
	// Use the seeded Guard so the template test can still verify its copy and clear.
	check := func(first, second int) {
		t.Helper()
		want := []CreatureSpell{{Spell: first}, {Spell: second}}
		if e.write {
			_, err := SaveLyraCreatureSpells(e.realm, creatureEntry, want)
			liveCheck(t, err)
		}
		list, err := ReadLyraCreatureSpells(e.realm, creatureEntry)
		liveCheck(t, err)
		if !list.Flat || list.Unavailable != "" || !reflect.DeepEqual(list.Spells, want) {
			t.Fatalf("Guard spells: got %+v, want %d then %d", list, first, second)
		}

		// Meld exposes the order but only accepts the standard priorities and conditions.
		// Check those independently on the Realm, including the fallback cast.
		rowID := func(spell int, priority, condition uint64) uint64 {
			t.Helper()
			var id uint64
			query := fmt.Sprintf("SELECT * FROM game_creature_spell WHERE creature_entry = %d AND spell_id = %d", creatureEntry, spell)
			e.row(t, query, func(r *stdb.Row) bool {
				id = r.Uint("id")
				return r.Uint("priority") == priority && r.Uint("condition") == condition && r.Uint("condition_value") == 0
			})
			return id
		}
		a, b := rowID(first, 10, 0), rowID(second, 20, 3)
		if a >= b {
			t.Fatalf("Guard spell row ids out of order: %d then %d", a, b)
		}
		e.row(t, fmt.Sprintf("SELECT spell_id FROM game_creature_cast WHERE creature_entry = %d", creatureEntry), func(r *stdb.Row) bool {
			return r.Uint("spell_id") == uint64(first)
		})
	}
	if e.write {
		check(133, 8690)
	}
	check(8690, 133)
}

func (e *liveEditor) loot(t *testing.T) {
	read := func() []LootCondition {
		rows, err := ReadLyraLootConditions(e.realm, "Death", patrolEntry)
		liveCheck(t, err)
		if len(rows) != 1 || rows[0].Item != 25 || rows[0].Chance != 7500 {
			t.Fatalf("loot: %+v", rows)
		}
		return rows
	}
	if e.write {
		rows := read()
		rows[0].Condition = 71
		_, err := SaveLyraLootConditions(e.realm, "Death", patrolEntry, rows)
		liveCheck(t, err)
	}
	if rows := read(); rows[0].Condition != 71 {
		t.Fatalf("condition: %+v", rows)
	}
}

func (e *liveEditor) teleport(t *testing.T) {
	if e.write {
		liveCheck(t, TeleportLyraCharacter(e.realm, "Melder", CharacterSpot{Map: 0, X: 100, Y: 100, Z: 10.5, O: 1.25}))
	}
	e.row(t, "SELECT * FROM game_character WHERE name = 'Melder'", func(r *stdb.Row) bool {
		return !r.Bool("online") && r.Uint("map_id") == 0 && r.Float("x") == 100 && r.Float("y") == 100 && r.Float("z") == 10.5 && r.Float("orientation") == 1.25
	})
}

func (e *liveEditor) spell(t *testing.T) {
	if e.write {
		rec, err := ReadLyraSpell(e.realm, e.data, 133)
		liveCheck(t, err)
		if rec.Build != 5875 || rec.Values["name"] != "Test bolt" {
			t.Fatalf("source: %v", rec.Values)
		}
		_, err = SaveLyraSpell(e.realm, e.data, 133, rec.Build, map[string]string{"name": "Edited bolt", "manaCost": "7"}, "", nil)
		liveCheck(t, err)
		copy, err := CreateLyraSpell(e.realm, e.data, 133, "", "Copied bolt")
		liveCheck(t, err)
		e.Spell = copy.Entry
	}
	for id, name := range map[int]string{133: "Edited bolt", e.Spell: "Copied bolt"} {
		rec, err := ReadLyraSpell(e.realm, e.data, id)
		liveCheck(t, err)
		if rec.Values["name"] != name || rec.Values["manaCost"] != "7" {
			t.Fatalf("spell %d: %v", id, rec.Values)
		}
		e.row(t, fmt.Sprintf("SELECT * FROM game_spell WHERE spell_id = %d", id), func(r *stdb.Row) bool {
			return r.String("name") == name && r.Uint("cost") == 7
		})
	}
}
