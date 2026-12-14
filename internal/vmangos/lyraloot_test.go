package vmangos

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLootConditionsKeepDistinctDrops(t *testing.T) {
	drops := []lyraDrop{
		{LootCondition: LootCondition{ID: "9007199254740992", Item: 25, Group: 2, Chance: 400, Quest: true, Condition: 7}, min: 1, count: 3},
		{LootCondition: LootCondition{ID: "9007199254740993", Item: 25, Group: 2, Chance: 250}, min: 2, count: 2},
	}
	rows := []LootCondition{drops[0].LootCondition, drops[1].LootCondition}
	rows[0].Condition = 0
	rows[1].Condition = 19
	for kind, variant := range map[string]string{"Death": "setCreatureLoot", "Pickpocket": "setPickpocketLoot", "Skinning": "setSkinningLoot"} {
		t.Run(kind, func(t *testing.T) {
			edit, err := lootConditionEdit(kind, 42, drops, rows)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(edit)
			if err != nil {
				t.Fatal(err)
			}
			key := `"creature_entry":42`
			quest1, quest2 := `,"quest_only":true`, `,"quest_only":false`
			if kind == "Skinning" {
				key = `"skin_loot_id":42`
				quest1, quest2 = "", ""
			}
			want := `{"` + variant + `":{` + key + `,"rows":[{"item_entry":25,"chance_bp":400,"min_count":1,"count":3,"group_id":2,"condition_id":0` + quest1 + `},{"item_entry":25,"chance_bp":250,"min_count":2,"count":2,"group_id":2,"condition_id":19` + quest2 + `}]}}`
			if string(raw) != want {
				t.Errorf("got %s, want %s", raw, want)
			}
		})
	}
	if _, err := lootConditionEdit("Death", 42, drops, []LootCondition{rows[1], rows[0]}); err == nil {
		t.Fatal("accepted stale row IDs")
	}
	drops[0].Equal = true
	if _, err := lootConditionEdit("Death", 42, drops, rows); err == nil || !strings.Contains(err.Error(), "equal-chance") {
		t.Fatal("would reset equal chances")
	}
}
