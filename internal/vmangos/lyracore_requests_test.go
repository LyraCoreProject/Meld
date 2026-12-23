package vmangos

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"Meld/internal/lyracore"
)

// Each key is a reducer and each value is its HTTP argument array, as in stdb.Client.Call.
// Spell edits are not here: LyraCore's importer writes them, and Meld sends them on unchanged.
func TestLyraCoreRequests(t *testing.T) {
	const entry = 5200500
	creature := Spawn{Kind: Creature, GUID: lyracore.PackCreatureGUID(entry, 1), Entry: entry, X: 1, Y: 2, Z: 3, RespawnMin: 300}
	patrol := creature
	patrol.Path = []PathPoint{{X: 4, Y: 5, Z: 6, WaitMs: 200, O: 1.5, WanderDistance: 2, ScriptID: 8, SourcePoint: 9}}
	object := Spawn{Kind: GameObject, GUID: 2, Entry: 1731, X: 7, Y: 8, Z: 9}
	spawns, _, err := lyraEdits([]Edit{
		{Spawn: object, Created: true},
		{Spawn: object, Original: &object},
		{Spawn: object, Deleted: true},
		{Spawn: creature, Created: true},
		{Spawn: patrol, Original: &creature},
		{Spawn: creature, Deleted: true},
	}, map[int]uint8{object.GUID: 0})
	if err != nil {
		t.Fatal(err)
	}

	vendor, _, err := lyraVendorEdit(entry, []VendorItem{{Item: 25, MaxCount: 3, Condition: 7}})
	if err != nil {
		t.Fatal(err)
	}
	items := []lyraItemEdit{
		{Create: &lyraItemCreate{Fields: lyraTestItem()}},
		{Update: &lyraItemUpdate{Entry: entry, Fields: lyraTestItem()}},
		vendor,
	}

	creatures := []lyraCreatureEdit{
		{Create: &lyraCreatureCreate{Fields: lyraTestCreature()}},
		{Update: &lyraCreatureUpdate{Entry: entry, Fields: lyraTestCreature()}},
		{Displays: &lyraCreatureDisplays{Entry: entry, Displays: []lyraCreatureDisplay{{100, 1.25, 1, 1, 0.5}}}},
		{SpellLink: &lyraCreatureSpellLink{CreatureEntry: entry, ListID: 901}},
	}
	for _, kind := range []string{"Death", "Pickpocket", "Skinning"} {
		row := LootCondition{ID: "1", Item: 25, Group: 2, Chance: 400, Quest: true, Condition: 7}
		edit, err := lootConditionEdit(kind, entry, []lyraDrop{{LootCondition: row, min: 1, count: 3}}, []LootCondition{row})
		if err != nil {
			t.Fatal(err)
		}
		creatures = append(creatures, edit)
	}
	for _, spells := range [][]CreatureSpell{{{Spell: 133}, {Spell: 17}}, nil} {
		edits, _, err := lyraSpellEdits(entry, spells)
		if err != nil {
			t.Fatal(err)
		}
		creatures = append(creatures, edits...)
	}

	lyraRequests := map[string]any{}
	lyraRequests["operator_apply_spawn_edits"] = []any{spawns}
	lyraRequests["operator_apply_item_edits"] = []any{items}
	lyraRequests["operator_apply_creature_edits"] = []any{creatures}
	got, err := json.MarshalIndent(lyraRequests, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	const path = "testdata/lyracore-requests.json"
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("Realm requests changed. Check the Module contract and regenerate with go test ./internal/vmangos -run TestLyraCoreRequests -update")
	}
}
