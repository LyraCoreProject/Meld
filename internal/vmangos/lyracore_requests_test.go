package vmangos

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// Each key is a reducer and each value is its HTTP argument array, as in stdb.Client.Call.
// Another _test.go file can add a reducer in init with lyraRequests[name] = []any{edits}.
var lyraRequests = map[string]any{}

func TestLyraCoreRequests(t *testing.T) {
	const entry = 5200500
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

	lyraRequests["operator_apply_item_edits"] = []any{items}
	lyraRequests["operator_apply_creature_edits"] = []any{creatures}
	// The importer owns the compiled schema. Capture the raw edits that actually crossed HTTP.
	lyraRequests["operator_apply_spell_edits"] = []any{lyraSpellRoundTrip(t)}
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
