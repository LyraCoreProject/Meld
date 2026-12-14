package vmangos

import (
	"fmt"
	"sort"
	"strconv"

	"Meld/internal/lyracore"
	"Meld/internal/stdb"
)

// LootCondition identifies a single drop even when item and group repeat.
// Keep the u64 row ID out of JavaScript numbers.
type LootCondition struct {
	ID        string `json:"id"`
	Item      uint32 `json:"item"`
	Group     uint32 `json:"group"`
	Chance    uint32 `json:"chance"`
	Quest     bool   `json:"quest"`
	Condition uint32 `json:"condition"`
	Equal     bool   `json:"equal"`
}

type lyraLootRow struct {
	Item      uint32 `json:"item_entry"`
	Chance    uint32 `json:"chance_bp"`
	Min       uint32 `json:"min_count"`
	Count     uint32 `json:"count"`
	Group     uint32 `json:"group_id"`
	Condition uint32 `json:"condition_id"`
	Quest     *bool  `json:"quest_only,omitempty"`
}

type lyraLootList struct {
	Creature uint32        `json:"creature_entry,omitempty"`
	Skin     uint32        `json:"skin_loot_id,omitempty"`
	Rows     []lyraLootRow `json:"rows"`
}

type lyraDrop struct {
	LootCondition
	min, count uint32
}

func readLyraDrops(realm *lyracore.Realm, kind string, key uint32) ([]lyraDrop, error) {
	var table string
	column := "creature_entry"
	switch kind {
	case "Death":
		table = "game_creature_loot"
	case "Pickpocket":
		table = "game_pickpocket_loot"
	case "Skinning":
		table = "game_skinning_loot"
		column = "skin_loot_id"
	default:
		return nil, fmt.Errorf("unknown loot kind %q", kind)
	}
	if key == 0 {
		return nil, fmt.Errorf("missing loot key")
	}
	t, err := realm.DB.Query(realm.Database, fmt.Sprintf("SELECT * FROM %s WHERE %s = %d", table, column, key))
	if err != nil {
		return nil, err
	}
	var drops []lyraDrop
	err = t.Each(func(r *stdb.Row) error {
		d := lyraDrop{LootCondition: LootCondition{
			ID:        strconv.FormatUint(r.Uint("id"), 10),
			Item:      uint32(r.Uint("item_entry")),
			Group:     uint32(r.Uint("group_id")),
			Chance:    uint32(r.Uint("chance_bp")),
			Quest:     r.Bool("quest_only"),
			Condition: uint32(r.Uint("condition_id")),
			Equal:     r.Bool("equal_chance"),
		}, min: uint32(r.Uint("min_count")), count: uint32(r.Uint("count"))}
		drops = append(drops, d)
		return nil
	})
	sort.Slice(drops, func(i, j int) bool {
		a, b := drops[i].ID, drops[j].ID
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})
	return drops, err
}

func ReadLyraLootConditions(realm *lyracore.Realm, kind string, key uint32) ([]LootCondition, error) {
	drops, err := readLyraDrops(realm, kind, key)
	if err != nil {
		return nil, err
	}
	rows := make([]LootCondition, len(drops))
	for i, d := range drops {
		rows[i] = d.LootCondition
	}
	return rows, nil
}

func lootConditionEdit(kind string, key uint32, drops []lyraDrop, rows []LootCondition) (lyraCreatureEdit, error) {
	var edit lyraCreatureEdit
	list := &lyraLootList{}
	switch kind {
	case "Death":
		edit.Death = list
		list.Creature = key
	case "Pickpocket":
		edit.Pickpocket = list
		list.Creature = key
	case "Skinning":
		edit.Skinning = list
		list.Skin = key
	default:
		return edit, refuse("", "unknown loot kind")
	}
	if len(rows) == 0 || len(rows) != len(drops) {
		return edit, refuse("", "loot changed; reload before editing")
	}
	for i, d := range drops {
		if rows[i].ID != d.ID {
			return edit, refuse("", "loot changed; reload before editing")
		}
		// The replacement API would silently reset equal_chance.
		if d.Equal {
			return edit, refuse("", "the realm cannot replace equal-chance lists without losing their distribution")
		}
		row := lyraLootRow{Item: d.Item, Chance: d.Chance, Min: d.min, Count: d.count, Group: d.Group, Condition: rows[i].Condition}
		if kind != "Skinning" {
			row.Quest = &d.Quest
		}
		list.Rows = append(list.Rows, row)
	}
	return edit, nil
}

func SaveLyraLootConditions(realm *lyracore.Realm, kind string, key uint32, rows []LootCondition) (Result, error) {
	drops, err := readLyraDrops(realm, kind, key)
	if err != nil {
		return Result{}, err
	}
	edit, err := lootConditionEdit(kind, key, drops, rows)
	if err != nil {
		return Result{}, err
	}
	return applyLyraCreatureEdits(realm, []lyraCreatureEdit{edit}, Result{Changed: 1})
}
