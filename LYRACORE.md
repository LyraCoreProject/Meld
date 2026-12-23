# LyraCore

What this fork (`LyraCoreProject/Meld`, branch `lyracore`) adds to upstream Meld (`Coldensjo/Meld`):
Meld edits a [LyraCore](https://github.com/LyraCoreProject/LyraCore) realm's world live, and builds and
starts Benilla. Upstream keeps its documentation out of the repository (a local, gitignored `docs/`
folder), so this fork's own notes live here.

## Realms (SpacetimeDB)

[LyraCore](https://github.com/LyraCoreProject/LyraCore) is a 1.12.1 server whose whole world (spawns,
templates, terrain, collision, players) lives in one SpacetimeDB database, the realm's Shard, which its
Native Host serves. With a Realm set, Meld ignores saved server folders and the last external
database configuration. Disconnect an active external database before choosing a Realm.
Clearing the Realm makes the saved folder available again.

- **`lyracore editor`** (LyraCore's CLI) builds this fork at the commit LyraCore pins and starts it on the
  local realm with `MELD_LYRACORE_URL`, `MELD_LYRACORE_DATABASE`, `MELD_LYRACORE_TOKEN_FILE` (the path
  of the realm's owner token, read again at each call) and `MELD_WOW_PATH` (the client folder). They
  hold for that session only (`lyraSession` in `app_lyracore.go`, `NewApp`), nothing is saved, and the
  LyraCore Realm dialog shows them read-only.
- Otherwise Edit › Preferences › Folders › LyraCore Realm… (`LyraCoreDialog.svelte`, bindings `LyraCore` and
  `SetLyraCore`) saves `config.LyraCore`: the SpacetimeDB URL, the Operator's token and the database.
- `internal/stdb` is the HTTP client: `SQL`/`Query` (`POST /v1/database/<db>/sql`, rows as raw JSON so
  a u64 stays exact; `Table.Each` reads them by column) and `Call` (`/call/<reducer>`, the arguments
  as a JSON array). Its SQL has no `IN` and no joins: lookups are OR-chained in batches
  (`lyraLookup`, 150 keys).
- `internal/lyracore` is the realm (`Realm.Database`, the Shard) and the guid helpers. A LyraCore guid
  is packed (`0xF130<<48 | entry<<24 | spawn id` for a creature, `0xF110<<48 | spawn id` for an object)
  and needs 64 bits; Meld's `guid` is the low 48 bits (`LowGUID`), an exact JavaScript number, and
  `CreatureGUID`/`ObjectGUID` add the high part back.
- `vmangos.ReadLyraSpawns` (`LoadSpawns` with a realm set) reads `game_creature_spawn` and
  `game_gameobject` rows of instance 0 in the region's bounds, their templates
  (`game_creature_template`, `game_gameobject_template`) and the creatures' patrols
  (`game_creature_waypoint`, in id order). A path keeps each point's wait, facing, wander distance,
  script and source point. Loading it leaves the stored movement type alone, including cyclic (3).
  The map ID comes from the client's Map.dbc (`clientMapID`).
- Save Spawns (`ApplySpawnEdits`, `vmangos.ApplyLyraSpawnEdits`) sends the region's edits to
  `operator_apply_spawn_edits`. Updates send `rest: null` to keep the creature's rest values.
  A refused batch leaves the edits pending. The realm shows committed edits at once.
  A game object update passes back the realm's `state`. Changes Meld cannot send, such as a
  creature's wander distance or formation, appear under “Not written”.
  A creature given another entry is deleted and created again because its guid holds the entry.
  The save message lists what this drops, including event links, formation, addon values and the
  respawn range. The editor reloads spawns after additions and replacements.
- New and replacement creatures with patrols need a second call. Meld compares the realm's guids
  before and after the first call and matches by entry and placement. If the patrol call fails,
  Save Spawns retries the pending paths on the new guids. If a reload fails, the next save retries
  that read first. Avoid concurrent creates at the same spot because the reducer returns no guid.
  The save limits are 256 edits, 256 points per patrol and 4,096 points in total.
  The creature and object lists for placing come from the realm's templates
  (`ListLyraCreatureTemplates`, `ListLyraObjectTemplates`, `SearchLyraCreatures`).
- With a realm set (`setRealmSaves` in `lib/state/saving.ts`, from `LyraCore()` at start and the
  LyraCore Realm dialog), the database editors' Save buttons (`templateEditor`, `rowList`) and Save
  Spawns go through `startRealmSaving`: the Saving bar reads "Updating the realm" over the editor's
  own label and shows at once, without the 400 ms delay a quick local save gets.
- A realm on another machine listens on its loopback, so Meld reaches it through an SSH tunnel to its
  `127.0.0.1:3000`.

### What a Realm can save

- **Compile All** writes changed tiles to the client's patch and saves pending spawn edits to the
  Realm, even if no tile changed. **Compile to Client** only writes the patch. The Realm keeps its
  old ground, water and collision. Creatures still follow the old terrain.
- **New World** maps can be saved as local `.wmap` files. Meld cannot publish them to a Realm or
  rebuild its server maps. Compile to Server and the CMaNGOS commands are unavailable.
- Zones and weather, portals and area triggers, flight paths, graveyards, transports and lifts
  cannot be edited on a Realm. Meld refuses client-only saves and imports of the corresponding
  tables. Moving a portal in the client alone would leave the Realm checking its old position.
- Existing object templates can be placed as spawns. Editing object templates, their loot and
  pages, quests, gossip and NPC messages is unavailable. Pasting pooled spawns drops the pool.
- The server controls, console actions, character and account tools, external database connection
  and SQL import and export are unavailable. Save Spawns applies changes directly to the Realm.

### LyraCore items and vendors

The Item Editor and the creature editor's Shop tab read the realm's `game_item_template` and
`game_npc_vendor`. All their writes call `operator_apply_item_edits`, once per save. They never
write SQL. SQL item import and export are unavailable with a realm set. The creature editor can
change the Vendor flag through `SaveCreature`, as described below.

`internal/vmangos/lyraitemfields.go` maps the realm row to the VMaNGOS column names the Item Editor
uses. Its typed fields and editor tags are the mapping's single definition. Column metadata comes
from those types. `itemTabs` hides fields absent from the record's columns. A save reads the current
realm row, applies the changed editor values and sends all 58 fields. Fields the editor cannot
express keep their current realm values. Unsupported submitted values appear under "Not written";
an unsupported primary stat leaves the entire primary-stat group unchanged. The reducer's Refusal
message reaches the editor through `TemplateSaved.refused`.
SpacetimeDB reports reducer failures with HTTP 530, as defined by its
[`reducer_outcome_response`](https://github.com/clockworklabs/SpacetimeDB/blob/master/crates/client-api/src/routes/database.rs).
Transport and server failures remain errors rather than editor Refusals.

The mapping follows LyraCore's importer at
[`6175c248`, `build_items_and_loot`](https://github.com/LyraCoreProject/LyraCore/blob/6175c24889203ca13a3a8d6b95e23d43e504fbbb/importer/src/world_import.rs)
and its [`it` column names](https://github.com/LyraCoreProject/LyraCore/blob/6175c24889203ca13a3a8d6b95e23d43e504fbbb/importer/src/dump.rs).
The reducer contract is [LyraCore PR 879](https://github.com/LyraCoreProject/LyraCore/pull/879).

| VMaNGOS editor column | LyraCore column or conversion |
|---|---|
| `class`, `subclass`, `name`, `display_id`, `quality`, `inventory_type` | Same names |
| `item_level`, `required_level`, `max_durability`, `buy_price`, `sell_price` | Same names |
| `stackable` | `max_stack` |
| `dmg_min1`, `dmg_max1`, `delay` | `damage_min`, `damage_max`, `delay_ms` |
| `stat_type1..10` and `stat_value1..10` | Sum type 3 into `stat_agility`, 4 into `stat_strength`, 5 into `stat_intellect`, 6 into `stat_spirit`, 7 into `stat_stamina`. Reads use those five slots in that order, with five empty slots. |
| `armor`, `block` | `stat_armor`, `block_value` |
| `spellid_1..5`, `spelltrigger_1..5` | Same names |
| `container_slots`, `sheath`, `bonding` | Same names |
| `holy_res`, `fire_res`, `nature_res`, `frost_res`, `shadow_res`, `arcane_res` | Same names |
| `required_skill`, `required_skill_rank`, `required_reputation_faction`, `required_reputation_rank`, `max_count` | Same names |
| `flags` | `item_flags` |
| `page_text`, `start_quest`, `bag_family`, `buy_count`, `food_type`, `random_property` | Same names |
| `allowable_class`, `allowable_race` | `allowed_class`, `allowed_race`; -1 becomes 1503 or 255, as in the importer. Reads keep the exact mask. |
| No editor equivalent | `stat_crit`, `stat_hit`, `restores_power` stay unchanged. The importer initializes them to 0, 0 and false. Crit and hit use basis points; Equip spells are separate fields. |
| Vendor `item`, `maxcount`, row order | `item_entry`, `max_count`, zero-based `slot` |

The editor cannot represent health or mana stat pairs, any other primary stat type, damage schools
or damage components 2 through 5. It also hides `description`, `material`, `duration`,
`other_team_entry`, `range_mod`, `ammo_type`, `spellcharges_*`, `spellppmrate_*`, `spellcooldown_*`,
`spellcategory_*`, `spellcategorycooldown_*`, `required_spell`, `required_honor_rank`,
`required_city_rank`, `area_bound`, `map_bound`, `extra_flags`, `lock_id`, `page_language`,
`page_material`, `min_money_loot`, `max_money_loot`, `wrapped_gift`, `set_id` and `disenchant_id`.
Any other column without an editor tag or a supported stat pair is also reported as not written
if submitted. Vendor `incrtime` and `itemflags` have no realm equivalent. The Shop
tab sends each offer’s condition through `setConditionalVendorOffers`. Enter zero to clear it.
The same item can appear under different conditions.

New items copy all fields of a base item or use common junk defaults, including stack and buy count
1 and unrestricted playable masks. New items of a kind take the supported usual values and median
delay and durability from realm items of that kind. The realm allocates entries in 5,200,500 through
5,999,999. Since the reducer returns no entry, Meld reads the highest entry in that range after
creation. Another Operator can create between the call and that read; the realm's create log is
the exact record when calls overlap. Do not use concurrent creates to identify a particular item.

The reducer refuses Package Item Range and Fixture-Reserved updates. There is no delete. Saves
respect the transaction limits of 64 edits, 128 offers per vendor and 512 offers per batch. Empty
vendor lists clear the offers. Successful writes discard Meld's item-list caches. Item updates
also mark the local WDB item cache stale, as in VMaNGOS mode. The realm separately refreshes online
wearers' stats and sends item queries to connected clients.

### LyraCore creatures

The Creature Editor reads `game_creature_template` and `game_creature_display` along with the
spell tables below. Creature writes use only `operator_apply_creature_edits`, including the
flight-path window's NPC flag change. LyraCore 0.1 defines the contract in
[`creatures.rs`](https://github.com/LyraCoreProject/LyraCore/blob/60438b40d/module/src/operator_content/creatures.rs).

`lyracreaturefields.go` holds the 37 fields of `CreatureFields` and their editor names. A save reads
that row again, applies changed values and submits the full row. Unmapped realm values stay
unchanged. Display changes share the template update's reducer call, so a Refusal leaves both
unchanged. HTTP 530 becomes `TemplateSaved.refused`; other HTTP failures remain errors.
`Result.SQL` contains the reducer edit array, and the HTTP body is `[edits]`.

| VMaNGOS editor column | Realm column or conversion |
|---|---|
| `name`, `subname`, `npc_flags`, `rank`, `trainer_type`, `trainer_class` | Same names |
| `trainer_race`, `trainer_spell`, `mount_display_id`, `damage_school`, `spawn_spell_id` | Same names |
| `level_min`, `level_max` | `level`, `max_level` |
| `faction`, `type`, `pet_family` | `faction_template`, `creature_type`, `creature_family` |
| `base_attack_time` | `base_attack_time_ms` |
| `gold_min`, `gold_max` | `money_min`, `money_max` |
| `skinning_loot_id` | `skin_loot_id`, a shared list reference |
| `health_min`, `health_max` | `health`, `max_level_health`, final endpoint values |
| `damage_min`, `damage_max`, `armor` | Same names, final values at minimum level |
| `display_id1..4` | Ordered display rows, by row id; first row supplies the template fallback |
| `display_scale1..4` | Display row `scale`, an absolute scale. Zero resolves the client's display scale, or 1 if absent. |
| `display_probability1..4`, `display_total_probability` | Row `weight`. A nonzero total must equal the weights; zero uses weight 1 up to the first empty slot and weight 0 afterwards, as in the importer. |
| `creature_spells.spellId_1..8` | First spell becomes `game_creature_cast.spell_id`. With two or more spells, each also becomes a spell row: first has priority 10, condition 0; others have priority 20, condition 3. All condition values are 0. |
| `spell_list_id` | The Spells tab shows the imported list id, the creature entry for a flat override, or 0 for empty. |

Current VMaNGOS computes stats from class-level rows, multipliers and damage variance. Those
inputs cannot be recovered from the realm's final stats. Meld exposes final health, damage and
armour in the Creature tab instead. `ClassLevelStats` reports that class-level stats are not
available on a LyraCore realm. The new-creature guide hides multipliers and explains its defaults:
100 health at both level endpoints, 1 to 2 damage and no armour. Final stats remain editable after
creation. Existing per-entry `game_creature_level_stats` rows stay unchanged; the realm decides
whether to use them or synthesize stats from the template.

The importer also derives `unit_flags` and `type_flags` from static flags and rank. Meld preserves
both masks instead of guessing lost source flags. It preserves `aggro_range` and
`pickpocket_loot_id` too. Pickpocket rows are keyed by creature entry, so changing that source id
would not select another list. Meld also preserves `aura_1` through `aura_4`, `immunity_flags` and
`traits` without exposing them. The importer splits a single aura string, moves the area immunity
bit elsewhere and derives traits from several columns.

Unsupported template columns are hidden and reported as not written if submitted. These include
`unit_class`, `civilian`, `racial_leader`, `gossip_menu_id`, `vendor_id`, `trainer_id`,
`equipment_id`, all stat multipliers,
`damage_variance`, `ranged_attack_time`, `xp_multiplier`, `speed_walk`, `speed_run`,
`movement_type`, `inhabit_type`, `detection_range`, `call_for_help_range`, `leash_range`, `ai_name`,
`script_name`, `spell_list_id`, `pet_spell_list_id`, `totem_spell_id`, `auras`,
`loot_id`, `pickpocket_loot_id`, `mechanic_immune_mask`, `school_immune_mask`, `immunity_flags`,
`static_flags1`, `static_flags2` and `flags_extra`. Any other column without a mapping is also
reported as not written.

Realm previews, spawn reads and template lists use the stored absolute scale without applying
the client display scale a second time.

Scale and weight changes keep each display row’s gender and bounding radius. New selections
use metadata from another template with that model. A model without a template row gets the importer's defaults, gender 0 and radius 0.389. Lists with
more than four effective displays are read-only in the Looks tab. A stale display list whose first
row differs from the template's display or scale is inactive in the realm; Meld shows the template
fallback and leaves the stored list alone until displays change. Display-use counts include the
template fallback and display rows, counted once per creature and model. Rows keyed by a
creature GUID are per-spawn overrides. Meld excludes them from counts, template edits and copies.

The Spells tab follows the Realm's precedence. A `game_creature_cast` or `game_creature_spell`
row overrides the list linked by `game_creature_spell_list`. Otherwise Meld displays the linked
`game_creature_spell_list_slot` spells in slot order. These lists are read-only because the
editor cannot preserve all their rules in a flat list. The binding refuses replacement too.
Clearing a flat override sends an empty spell vector and a null cast, revealing any imported
list again. Custom flat priorities, conditions and fallback combinations can only be cleared.
One spell sets just the fallback. The tab hides probability, target, target parameters, cast
flags, delays and script id. Nonzero submitted values are reported as not written.

Creation copies all 37 fields from a base and replaces the name, or uses display 49, faction 35,
level 1, type 7, scale 1, attack time 2000 ms and aggro range 20. Trainer restrictions, mount,
auras, damage school, immunity flags, spawn spell and traits start at zero on a plain creature.
The realm checks that the faction exists. It allocates entries in
5,200,500 through 5,999,999. Meld reads the highest entry in that range, with the same concurrent
creation limitation as items. A second transaction copies the displays and flat spells and
links the base's imported spell list with `setCreatureSpellList` and empty `slots`, leaving
shared rows intact. Failure reports the already-created entry. Death and pickpocket loot are
not copied. Skinning keeps its shared list reference. The Loot tab edits conditions on death, pickpocket and shared skinning rows.
Zero clears a condition. Lists with equal chances are read-only because the replacement API
would reset their distribution. There is no creature delete operation.

Successful writes clear the Go creature-list and display caches. Template saves and creation
invalidate the frontend creature lists and display picker; template saves retain WDB pruning.
The realm respawns affected live authored creatures, subject to its 2,000-creature batch cap.
It limits batches to 64 edits, each replacement list to 128 rows and the batch to 512 list rows.

Equipment controls are unavailable because the realm has no equipment templates. Messages,
Quests, the object and quest editors, and object loot show a not-yet-supported state. A binding
that still needs VMaNGOS refuses with that message when a realm is set, even if a VMaNGOS folder
is also configured.

### Play Here and Launch on a LyraCore realm

With a realm set, Game › Play Here and Launch's entry at the camera move the Game Login's
character through the realm's `operator_teleport_character` (LyraCore
[PR 918](https://github.com/LyraCoreProject/LyraCore/pull/918)), not SOAP and the VMaNGOS character
database, so they need no VMaNGOS folder. `vmangos.TeleportLyraCharacter` makes the call. In the
world, the realm teleports the character; logged out, it sets the saved position, so the next login
enters there. Launch closes the game first, then calls `PlaceLyraCharacter`, which asks again for up
to 10 seconds while the realm still holds the character online and refuses with "retry after
logout". A Refusal (dead, a ghost, in combat, on a taxi flight, aboard a transport, a map that needs
an Instance) reaches the status line as the realm's own message. The realm keeps `z` as sent.

With a saved login, Meld passes the name from `game_realm` to Benilla as `WOW_REALM`.
For multiple rows it uses `game_realm_list_settings.local_realm`, defaulting to id 1 as the Module
does. Benilla builds with realm selection use that name. Builds that always select the first Realm
ignore it. The Realm's `address` includes the **world** port, which Benilla receives in the realm
list. Benilla's `WOW_HOST` selects the **login** server. The Module does not store that endpoint
in the Realm list, so Meld leaves the environment and Benilla's realmlist setting in control of it.

### Meld's patch on a LyraCore client

With a realm set through the session or Preferences, Meld writes **`patch-4.MPQ`**. LyraCore's
`lyracore client sync` owns `patch-3.MPQ`. VMaNGOS mode still writes `patch-3.MPQ`.
[`internal/mpq/set.go`](internal/mpq/set.go), `priority` and `Set.ReadPrefix`, model the 1.x
client's patch load order: numbered patches override earlier patches, so patch-4 loads after
patch-3. The synthetic `TestLyraPatchKeepsRealmArchiveAndPendingSeparate` checks that order in
Meld's reader; it does not launch a 1.12 client.

`internal/clientpatch` marks each client data folder that serves a realm (`clientpatch.Configure`),
and upstream's patch-name helpers honour it: `clientbuild.PatchFor`, so `vmangos.PatchPath`, and
`mpq.Set.PatchName`, which a set opened from that folder answers. Writers, backups, base-tile reads,
icon ownership checks and sandbox copies take the name from those, so they use patch-4. Reads that exclude Meld's patch still
include the realm's patch-3. Pending files have separate queues for patch-3 and patch-4, including
their overlays, so switching the realm setting cannot flush one archive's waiting files into the
other. A sandbox copies Meld's selected patch and links the other archives.

### LyraCore spell saves

`ReadSpell`, `SaveSpell` and `CreateSpell` use the Realm path when one is configured.
`MELD_LYRACORE_SPELL_COMPILER` names LyraCore's `native-host/editor-spells.py`. The
LyraCore launcher sets it. The script builds and runs `lyracore-importer` locally.
`MELD_LYRACORE_WORLD_SOURCE` can override its default World Source SQLite path.
The compiler receives no token. Meld reads the Owner Token file for its Realm requests.

The initial editable row comes from the Operator's World Source, selected through build 5875.
After a save, the Realm's private `game_operator_spell_source` table supplies the full source
row. SQL returns `fields` as positional `[name, value]` pairs. The reducer takes named objects.
Spell.dbc cannot supply server-only flags, bonus coefficients or scripts. The compiled
Realm tables cannot reconstruct them either. The source and compiled rows commit together.

Meld extracts `SpellCastTimes.dbc`, `SpellRange.dbc`, `SpellDuration.dbc`, `SpellRadius.dbc` and
`SpellVisual.dbc` from its current client chain and pending files. When the same save designs
a new visual, the compiler sees the planned visual table. Meld sends the full source row to
the importer as JSON on stdin. It forwards the returned JSON unchanged to
`operator_apply_spell_edits`, including 64-bit numeric fields. Reads use SQL and writes
use that reducer only. HTTP 530 is a Refusal, and other HTTP failures remain errors.
The reducer refuses a concurrently allocated id instead of overwriting another spell.

After the Realm commits, Meld writes Spell.dbc and new icon or visual rows into `patch-4.MPQ`.
It keeps `patch-3.MPQ` for `lyracore client sync`. A failed patch write reports the committed
Realm save and how to retry. Creating a spell reports its id even if the patch write fails.
SQL spell import and export are unavailable on a Realm. Creature spell lists still call the
creature reducer. The VMaNGOS path keeps its SQL save and reload behavior.

The 0.1 spell reducer does not carry `game_spell_tool`, `game_spell_follow_up` or
`game_spell_area_mode`. Updates leave those rows alone and copies do not inherit them.

New spell ids come from LyraCore's Operator Spell Range, 60,000 through 65,535. The 1.12 initial
spellbook packet carries 16-bit spell ids, so a spell a Character learns must stay below 65,536.
This change does not alter that packet.

## Benilla builds

- **Game › Build Benilla** (Rebuild Benilla once built; also Edit › Preferences › Folders › Build
  Benilla) runs `cargo build --release -p benilla` in the Benilla folder, in the background
  (`App.BuildBenilla`, `game.BuildBenilla`). The item shows the crate cargo is compiling, the status
  line says when it is done or gives cargo's first error, and the session log gets cargo's output.
  Picking an unbuilt Benilla as the game client (Edit › Preferences › Game) starts the build and picks
  Benilla once it works. Meld finds cargo on PATH or in `~/.cargo/bin`, where rustup puts it, since a
  Meld started from the desktop may not have the shell's PATH.
- The Game client's Benilla entry (`benillaLabel`) says when the folder is missing, the build is
  missing or failed, or a build is running.
- **Off Windows** cargo builds `benilla` and `meld-benilla` without `.exe`. `game.BenillaExe` looks
  for those names first, then the `.exe` names (a build under Wine).
- On a LyraCore realm, Game › Play Here calls the realm's `operator_teleport_character` instead of
  the SOAP console (see "Play Here and Launch on a LyraCore realm" above).

## Other environment

- `MELD_HEADLESS=1` starts the window hidden (a machine with no screen, where the editor is used from
  a browser on the dev page), so WebKit draws nothing for no one.

## Tests

### Spawns

- Unit: `internal/stdb` (`TestSQLReadsRowsByColumn`: a u64 guid, a float, a string and a Timestamp read
  by column, a missing column an error; `TestCallSendsArgsAsArray`), `internal/lyracore` (guids survive
  `LowGUID` and back and stay under 2^53), `internal/vmangos` `TestLyraEdits*` (the operator SpawnEdits
  a save sends: add, change, delete, a creature recreated under another entry, a patrol, the fields
  LyraCore lacks, the call's limits).
- Live: start the local realm (`./lyracore dev up` in LyraCore), then `LYRA_URL=http://127.0.0.1:3000
  LYRA_TOKEN_FILE=<LyraCore>/.lyracore/native-owner-token WOW_DIR=<client> go test ./internal/vmangos -run
  TestReadLyraSpawnsLive -v` reads Azeroth tile (32, 48), Northshire: on 2026-10-22 308 spawns (235
  monsters, 21 NPCs, 52 objects), all named and modelled, 16 with a patrol.
- In the app: `./lyracore editor` in LyraCore, open Northshire, move a creature, Save Spawns; the status
  says "live now" and the creature stands at its new place in the game without a restart.
- By hand with curl: `curl -H "Authorization: Bearer $T" --data "SELECT * FROM game_creature_spawn WHERE
  map_id = 0 AND x > -9000 AND x < -8800 LIMIT 5" http://127.0.0.1:3000/v1/database/lyracore/sql`.

### Items and vendors

- `go test ./internal/vmangos . -run 'LyraItem|LyraPatch|LyraClient|ApplyLyraItem' -v` checks the
  mapping in both directions, defaults, unsupported values, numeric bounds, complete reducer JSON,
  fresh-row preservation, limits, Refusal messages and patch selection. The HTTP test accepts only
  SELECTs and `operator_apply_item_edits`. Patch tests use synthetic archives and temporary folders.
- `TestLyraPatchKeepsRealmArchiveAndPendingSeparate` checks patch-4 priority, preservation of patch-3,
  base reads, overlays, separate pending queues and a sandbox copy that is not a link to Meld's patch.
  `TestLyraClientPatchChoice` covers session settings, saved settings and unchanged VMaNGOS selection,
  including a session whose token cannot be read.
- `TestApplyLyraItemEditsLive` creates an item, renames it, changes strength, replaces a vendor list
  and reads both back. It restores the vendor list but leaves the created item because the reducer
  has no item delete. Run only against a disposable realm with a creature template already seeded:
  `LYRA_THROWAWAY=1 LYRA_URL=http://127.0.0.1:<free-port> LYRA_DATABASE=<database>
  LYRA_TOKEN_FILE=<operator-token-file> WOW_DIR=<client> go test ./internal/vmangos -run
  '^TestApplyLyraItemEditsLive$' -v`. Port 3000 is refused. Build and publish the Module from PR 879
  into that disposable realm and claim its Operator first. Neither this test nor its setup belongs
  on an existing realm. Creation readback has the concurrent-Operator race documented in
  "LyraCore items and vendors" above.
- Manual checks still needed: open an item and the Shop tab with no VMaNGOS path, save and see
  "Live now", see unsupported values reported, and inspect a connected client's tooltip and wearer
  stats. Change an item icon, then confirm ItemDisplayInfo.dbc is in patch-4 while patch-3 is
  byte-identical. Check the queued write on Windows with the game open.

### Creature editor

`go test ./internal/vmangos -run TestLyraCoreRequests` checks the HTTP argument arrays in
`internal/vmangos/testdata/lyracore-requests.json` against the request structs. Append
`-update` to regenerate the file on a POSIX host with Python 3. Each key names a reducer.
A separate test file can register more examples in `init` with `lyraRequests[name] = []any{edits}`.
Spell examples come from a synthetic compiler through the save and create paths. LyraCore
can decode the fixture against its Module without a client or a running Realm.

`go test ./internal/vmangos -run 'TestLyraCreature' -count=1` checks full-row mapping,
column metadata, display slots and importer weight rules, client scale defaults, display-use
counts, spell-list conversion, reducer JSON, unsupported values, Refusals, fresh reads,
creation copies and cache invalidation. The HTTP test realm accepts SELECT reads and only the
creature reducer endpoint. `go test -short .` includes sandbox and unavailable-editor checks,
with a VMaNGOS folder deliberately configured alongside the realm.

`TestApplyLyraCreatureEditsLive` needs `LYRA_URL`, `LYRA_TOKEN_FILE`, `WOW_DIR`,
`LYRA_THROWAWAY=1` and optionally `LYRA_DATABASE`. It refuses port 3000. Use a disposable realm
running LyraCore PR 880 with `debug_reducers,package_test_fixture`. The blank Module needs a
faction template 35 fixture; the reducer checks references. Prepare that faction before the test.
The test creates a template, saves its name, NPC flags and two displays, sets two fixture spells,
reads everything back, copies the creature with its displays and spells, then clears spells. It leaves created templates because there is no delete.
It sends every creature mutation through `operator_apply_creature_edits`.

The October 28, 2026 run built Module `f7c03e97a036601fe4b3085d34f9675521c92817` from a
scratch copy, published it to an in-memory standalone on port 59697, and claimed the Operator.
The standalone's installed CLI uses explicit JWT private/public key paths instead of a key
directory flag. One faction fixture row was inserted before the live test, outside Meld.
The final live test passed. No production realm was used.

Manual checks still needed: edit and save a creature through Wails, see its model and scale in
Meld and the 1.12.1 client, confirm WDB pruning after an actual game exit, and confirm that the
realm's respawn and client query refresh are visible. Also check that realm Messages and Quests
show their short unsupported state and equipment controls stay hidden.
