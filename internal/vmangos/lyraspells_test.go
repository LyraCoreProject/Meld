package vmangos

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"Meld/internal/lyracore"
	"Meld/internal/mpq"
	"Meld/internal/stdb"
)

type lyraSpellSourceField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func TestLyraSpellFullSaveAndReadback(t *testing.T) {
	lyraSpellRoundTrip(t)
}

func lyraSpellRoundTrip(t *testing.T) []json.RawMessage {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the compiler process fixture uses a POSIX executable script")
	}
	data := t.TempDir()
	record := make([]uint32, 173)
	record[0] = 133
	vis, kits := visualTables()
	files := []mpq.File{{Name: SpellVisualPath, Data: vis}, {Name: SpellVisualKitPath, Data: kits}, {Name: SpellPath, Data: dbcBytes(173, [][]uint32{record}, "\x00")},
		{Name: SpellIconPath, Data: dbcBytes(2, [][]uint32{{1, 1}}, "\x00Interface\\Icons\\Old\x00")}}
	for _, name := range []string{"SpellCastTimes.dbc", "SpellRange.dbc", "SpellDuration.dbc", "SpellRadius.dbc"} {
		files = append(files, mpq.File{Name: `DBFilesClient\` + name, Data: []byte("fixture")})
	}
	if err := os.WriteFile(filepath.Join(data, "base.MPQ"), mpq.Write(files), 0600); err != nil {
		t.Fatal(err)
	}
	compiler := filepath.Join(t.TempDir(), "compiler")
	script := `#!/usr/bin/env python3
import json, pathlib, sys
assert sys.argv[1:4] == ['--compile-spell-edits', '-', '--dbc']
dbc = pathlib.Path(sys.argv[4])
assert {p.stem for p in dbc.glob('*.dbc')} == {'SpellCastTimes', 'SpellRange', 'SpellDuration', 'SpellRadius', 'SpellVisual'}
request = json.load(sys.stdin)[0]
source = request['source']
if not request['create']:
    assert source['spellVisual1'] == '11'
    assert int.from_bytes((dbc / 'SpellVisual.dbc').read_bytes()[4:8], 'little') == 2
assert source['customFlags'] == '1024'
assert source['effectBonusCoefficient1'] == '0.5'
# A synthetic importer result, including one child of each kind and a full-width u64.
id = int(source['entry'])
spell = dict.fromkeys(('''power_type cost cast_time_ms gcd_ms cooldown_ms range_yd duration_ms dispel_type mechanic
max_stacks aura_interrupt attributes spell_level max_level cast_flags stances family_name
proc_flags proc_chance proc_charges max_duration_ms custom_flags min_target_level
single_target_key form_mask form_exclude attributes_ex_2 duration_index category
category_cooldown_ms equipped_item_class equipped_item_subclass_mask
equipped_item_inventory_mask attributes_ex_3 attributes_ex_4 damage_class gcd_category
interrupt_flags channel_interrupt_flags prevention_type max_affected_targets speed_yps
attributes_ex cost_per_second min_range_yd base_level cost_per_level cost_percentage
cost_per_second_per_level recovery_ms required_targets allowed_targets spell_focus
target_creature_type caster_aura_state target_aura_state max_target_level first_unit_target
cast_time_per_level_ms min_cast_time_ms admission_flags''').split(), 0)
spell.update(is_negative=False, spell_id=id, name=source['name'], family_flags=int(source['spellFamilyFlags']), school_mask=4, visual_id=int(source['spellVisual1']))
spelleffect = dict.fromkeys(('''effect_index base_points die_sides per_level period_ms target radius_yd chain_targets
trigger_spell effect_mechanic p0 p0_kind p1 script_id points_per_combo''').split(), 0)
spelleffect.update(enters_combat=False, equip_supported=False, modifier_mask_high=0, id=id << 2, spell_id=id, kind=2, bonus_coefficient=0.5)
edit = dict(create=request['create'], spell=spell, effects=[spelleffect],
            reagents=[dict(id=id << 3, spell_id=id, item_entry=25, count=1)],
            metadata=[dict(spell_id=id, exclude_caster=False, aura_1=0, aura_2=0, aura_3=0, effect_delay=0, later_source=False)],
            source=[dict(name=k, value=v) for k,v in sorted(source.items())], trainers=request['trainers'])
print(json.dumps([edit], sort_keys=True))
`
	if err := os.WriteFile(compiler, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MELD_LYRACORE_SPELL_COMPILER", compiler)
	source := []lyraSpellSourceField{{"entry", "133"}, {"build", "5875"}, {"name", "Fireball"}, {"customFlags", "1024"}, {"effectBonusCoefficient1", "0.5"}, {"spellFamilyFlags", "0"}, {"spellIconId", "1"}, {"spellVisual1", "10"}}
	var edits []json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/call/operator_apply_spell_edits") {
			var args [][]struct {
				Source []lyraSpellSourceField `json:"source"`
			}
			if err := json.Unmarshal(b, &args); err != nil || len(args) != 1 || len(args[0]) != 1 {
				t.Errorf("body %s: %v", b, err)
				w.WriteHeader(400)
				return
			}
			source = args[0][0].Source
			var raw [][]json.RawMessage
			if err := json.Unmarshal(b, &raw); err != nil {
				t.Error(err)
				return
			}
			edits = append(edits, raw[0][0])
			return
		}
		if !strings.HasPrefix(string(b), "SELECT ") {
			t.Errorf("SQL write: %s", b)
		}
		switch {
		case strings.Contains(string(b), "game_operator_spell_source"):
			pairs := make([][2]string, len(source))
			for i, field := range source {
				pairs[i] = [2]string{field.Name, field.Value}
			}
			fields, _ := json.Marshal(pairs)
			writeLyraTable(t, w, stdb.Table{Columns: []string{"fields"}, Rows: [][]json.RawMessage{{fields}}})
		case strings.Contains(string(b), "game_trainer_spell"):
			writeLyraTable(t, w, creatureTableForTest(t, map[string]uint64{
				"id": 9007199254740993, "trainer_entry": 42, "spell_id": 133, "cost": 15, "required_level": 1,
				"learn_skill_line": 0, "learn_skill_cap": 75, "required_skill": 0, "required_skill_value": 0,
			}))
		default:
			writeLyraTable(t, w, stdb.Table{Columns: []string{"spell_id"}, Rows: [][]json.RawMessage{{json.RawMessage("133")}}})
		}
	}))
	defer server.Close()
	realm := &lyracore.Realm{DB: &stdb.Client{URL: server.URL}, Database: "test"}
	design, err := ReadSpellVisual(data, 10)
	if err != nil {
		t.Fatal(err)
	}
	design.Area = 9
	saved, err := SaveLyraSpell(realm, data, 133, 5875, map[string]string{"name": "Edited bolt", "spellFamilyFlags": "18446744073709551615"}, "NewIcon", &design)
	if err != nil {
		t.Fatal(err)
	}
	if len(edits) != 1 || saved.IconAdded != "NewIcon" || len(saved.Files) != 3 {
		t.Fatalf("save %+v, calls %d", saved, len(edits))
	}
	client, err := parseDBC(saved.Files[2].Data)
	if err != nil {
		t.Fatal(err)
	}
	row, _ := client.row(133)
	if client.str(row, spellFName) != "Edited bolt" {
		t.Fatal("client name was not saved")
	}
	reread, err := ReadLyraSpell(realm, data, 133)
	if err != nil {
		t.Fatal(err)
	}
	if reread.Values["spellFamilyFlags"] != "18446744073709551615" || reread.Values["effectBonusCoefficient1"] != "0.5" {
		t.Fatalf("readback: %+v", reread)
	}

	created, err := CreateLyraSpell(realm, data, 133, "", "Copied bolt")
	if err != nil {
		t.Fatal(err)
	}
	if created.Entry != 60000 || len(edits) != 2 {
		t.Fatalf("create: %+v, calls %d", created, len(edits))
	}
	copied, err := parseDBC(created.File.Data)
	if err != nil {
		t.Fatal(err)
	}
	copiedRow, ok := copied.row(uint32(created.Entry))
	if !ok || copied.str(copiedRow, spellFName) != "Copied bolt" {
		t.Fatal("new spell missing from client file")
	}
	return edits
}

func TestLyraSpellRefusalIsDistinctFromTransportLoss(t *testing.T) {
	for _, status := range []int{530, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "spell cannot be saved", status) }))
			defer server.Close()
			realm := &lyracore.Realm{DB: &stdb.Client{URL: server.URL}, Database: "test"}
			err := applyLyraSpell(realm, json.RawMessage(`[]`))
			if err == nil || (Refused(err) != nil) != (status == 530) {
				t.Fatalf("status %d: %v", status, err)
			}
		})
	}
}
