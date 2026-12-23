package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"Meld/internal/stdb"
	"Meld/internal/vmangos"
)

// LoadSpawns reads the creatures and game objects the server's world database places in a block of
// tiles. It needs the VMaNGOS server folder and the server's database running, or an external
// database (#856), whose map IDs then come from the client's Map.dbc (#883), or else a LyraCore
// realm, whose SpacetimeDB it reads instead when one is set.
func (a *App) LoadSpawns(mapName string, x, y, size int) ([]vmangos.WorldSpawn, error) {
	if realm, dataDir, err := a.lyraRealmAndData(); err != nil || realm != nil {
		if err != nil {
			return nil, err
		}
		return vmangos.ReadLyraSpawns(realm, dataDir, mapName, x, y, size)
	}
	server, dataDir, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.ReadSpawns(server, dataDir, mapName, x, y, size)
}

// SpawnLook dresses a creature display with an equipment and a pose, for a spawn whose display,
// equipment, stand state, emote or sheath state was edited.
func (a *App) SpawnLook(display, equipment, stand, emote, sheath int) (vmangos.LookResult, error) {
	if realm, dataDir, err := a.lyraRealmAndData(); err != nil || realm != nil {
		if err != nil {
			return vmangos.LookResult{}, err
		}
		// Realm scales already include the client display scale.
		look, err := vmangos.CreatureLook("", dataDir, display, 0, stand, emote, sheath)
		look.DisplayScale = 1
		return look, err
	}
	server, dataDir, err := a.serverAndData()
	if err != nil {
		return vmangos.LookResult{}, err
	}
	return vmangos.CreatureLook(server, dataDir, display, equipment, stand, emote, sheath)
}

func (a *App) ListWeapons() ([]vmangos.WeaponEntry, error) {
	if a.LyraCore().URL != "" {
		return nil, errors.New("equipment templates are not available on a LyraCore realm")
	}
	server, dataDir, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.ListWeapons(server, dataDir)
}

// Items are ordered main hand, off hand, ranged.
func (a *App) EquipmentItems(id int) ([3]int, error) {
	if a.LyraCore().URL != "" {
		return [3]int{}, errors.New("equipment templates are not available on a LyraCore realm")
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return [3]int{}, err
	}
	return vmangos.EquipmentItems(server, id)
}

// Display IDs are ordered main hand, off hand, ranged.
func (a *App) EquipmentDisplays(ids []int) (map[int][3]int, error) {
	if a.LyraCore().URL != "" {
		return nil, errors.New("equipment templates are not available on a LyraCore realm")
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.EquipmentDisplays(server, ids)
}

// Creates a missing template for main hand, off hand and ranged; all zero returns 0.
func (a *App) EquipmentFor(items [3]int) (int, error) {
	if a.LyraCore().URL != "" {
		return 0, errors.New("equipment templates are not available on a LyraCore realm")
	}
	server, _, err := a.serverForWrite()
	if err != nil {
		return 0, err
	}
	return vmangos.EquipmentFor(server, items)
}

// GameEvents lists the world database's events (holidays, the Darkmoon Faire, invasions), for showing
// the spawns of each.
func (a *App) GameEvents() ([]vmangos.GameEvent, error) {
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.GameEvents(server)
}

// SpawnEmotes lists the client's emotes, for picking a spawn's looping emote.
func (a *App) SpawnEmotes() ([]vmangos.Emote, error) {
	dataDir, err := a.clientDataDir()
	if err != nil {
		return nil, err
	}
	return vmangos.Emotes(dataDir)
}

// SpawnTeleports lists where a creature (kind "creature") or game object (kind "object") spawn sends
// a player or moves itself: its gossip, the spells it casts and the scripts it runs (#306, #308).
func (a *App) SpawnTeleports(kind string, entry, guid int) ([]vmangos.SpawnTeleport, error) {
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.SpawnTeleports(server, kind, entry, guid)
}

// SpawnScripts lists the scripts attached to a creature (kind "creature") or game object (kind
// "object") spawn in the world database: its template's C++ script and AI, an object's use and event
// scripts, a creature's EventAI events and path scripts (#137).
func (a *App) SpawnScripts(kind string, entry, guid int) ([]vmangos.SpawnScript, error) {
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.SpawnScripts(server, kind, entry, guid)
}

// ScriptCommands lists the commands of script id in one of the script tables SpawnScripts names
// (#736).
func (a *App) ScriptCommands(table string, id int) ([]vmangos.ScriptCommand, error) {
	server, _, err := a.serverAndData()
	if err != nil {
		return nil, err
	}
	return vmangos.ScriptCommands(server, table, id)
}

// NextObjectGUID is the first free game object guid of the world database, for placed objects.
func (a *App) NextObjectGUID() (int, error) {
	if realm, err := a.lyraRealm(); err != nil || realm != nil {
		return lyraPlaceholderGUID, err
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return 0, err
	}
	return vmangos.NextObjectGUID(server)
}

// NextPoolEntry is the first spawn pool entry the world database doesn't use yet, for a pool made
// in the editor.
func (a *App) NextPoolEntry() (int, error) {
	server, _, err := a.serverAndData()
	if err != nil {
		return 0, err
	}
	return vmangos.NextPoolEntry(server)
}

// NextCreatureGUID is the first creature guid the world database doesn't use yet, for creatures
// placed in the editor.
func (a *App) NextCreatureGUID() (int, error) {
	if realm, err := a.lyraRealm(); err != nil || realm != nil {
		return lyraPlaceholderGUID, err
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return 0, err
	}
	return vmangos.NextCreatureGUID(server)
}

// CheckSpawnIDs tells File › Check Map what the world database has under the unsaved spawns' guids
// and entries (#195).
func (a *App) CheckSpawnIDs(q vmangos.SpawnIDQuery) (vmangos.SpawnIDReport, error) {
	// A LyraCore realm gives new spawns their guids, so no unsaved guid can clash.
	if realm, err := a.lyraRealm(); err != nil || realm != nil {
		return vmangos.SpawnIDReport{}, err
	}
	server, _, err := a.serverAndData()
	if err != nil {
		return vmangos.SpawnIDReport{}, err
	}
	return vmangos.CheckSpawnIDs(server, q)
}

// CheckWorldData tells File › Check Map's World data group which rows the id columns of the map's
// creature and object templates name that the world database (or, for a lock, the client) lacks (#951).
func (a *App) CheckWorldData(q vmangos.WorldDataQuery) (vmangos.WorldDataReport, error) {
	server, dataDir, err := a.serverAndData()
	if err != nil && server == "" && !externalOn() {
		return vmangos.WorldDataReport{}, err
	}
	return vmangos.CheckWorldData(server, dataDir, q)
}

// ModelAnimations lists the animations an M2 model has, for the creature editor's preview.
func (a *App) ModelAnimations(model string) ([]vmangos.AnimInfo, error) {
	dataDir, err := a.clientDataDir()
	if err != nil {
		return nil, err
	}
	return vmangos.ModelAnimations(dataDir, model)
}

// SpawnEditSQL turns a region's spawn edits into SQL for the world database, without running it, in
// the schema of core ("vmangos", "cmangos-classic", "cmangos-tbc" or "azerothcore": Edit › Preferences › Compile and export › Spawn
// SQL for, #894). Another core than VMaNGOS takes the map's ID from the client's Map.dbc, since the
// VMaNGOS server's isn't its, and the items of the spawns' equipment from the VMaNGOS database when
// there is one, since its equipment ids aren't the core's (#1042; the SQL lists what it couldn't read).
// A LyraCore realm has no SQL to export.
func (a *App) SpawnEditSQL(mapName string, x, y, size int, edits []vmangos.SpawnEdit, coreName string) (vmangos.Result, error) {
	if realm, err := a.lyraRealm(); err != nil || realm != nil {
		if err != nil {
			return vmangos.Result{}, err
		}
		return vmangos.Result{}, errors.New("a LyraCore realm has no SQL to export; Save Spawns writes the edits into it")
	}
	core := vmangos.ParseCore(coreName)
	if core != vmangos.VMaNGOS {
		dataDir, err := a.clientDataDir()
		if err != nil {
			return vmangos.Result{}, err
		}
		var from vmangos.VMaNGOSRows
		equipIDs, scriptIDs := vmangos.SpawnEquipmentIDs(edits), vmangos.SpawnPathScriptIDs(edits)
		if len(equipIDs) > 0 || len(scriptIDs) > 0 {
			if server, _, err := a.serverAndData(); err == nil {
				from.Equipment, _ = vmangos.EquipmentItemsOf(server, equipIDs)
				from.Scripts, _ = vmangos.MovementScriptsOf(server, scriptIDs)
			}
		}
		return vmangos.SpawnSQL(core, "", dataDir, mapName, x, y, size, edits, from, time.Now())
	}
	server, dataDir, err := a.serverAndData()
	if err != nil {
		return vmangos.Result{}, err
	}
	return vmangos.SpawnSQL(core, server, dataDir, mapName, x, y, size, edits, vmangos.VMaNGOSRows{}, time.Now())
}

// ApplySpawnEdits writes a region's spawn edits into the world database, or into the LyraCore
// realm when one is set, which shows them at once. What was run (the SQL, or the realm's reducer
// argument) is kept in <user cache>/Meld/spawn-sql, so what changed can be looked up.
func (a *App) ApplySpawnEdits(mapName string, x, y, size int, edits []vmangos.SpawnEdit) (vmangos.Result, error) {
	if realm, dataDir, err := a.lyraRealmAndData(); err != nil || realm != nil {
		if err != nil {
			return vmangos.Result{Live: true, SpawnRefused: err.Error()}, nil
		}
		res, err := vmangos.ApplyLyraSpawnEdits(realm, dataDir, mapName, x, y, size, edits)
		keepSpawnRecord(mapName, ".json", res.SQL)
		return lyraSpawnResult(res, err)
	}
	server, dataDir, err := a.serverForWrite()
	if err != nil {
		return vmangos.Result{}, err
	}
	// A new spawn whose guid another spawn took since must not replace that spawn (#199).
	if err := vmangos.CheckCreatedGUIDs(server, edits); err != nil {
		return vmangos.Result{}, err
	}
	res, err := vmangos.SpawnSQL(vmangos.VMaNGOS, server, dataDir, mapName, x, y, size, edits, vmangos.VMaNGOSRows{}, time.Now())
	if err != nil {
		return res, err
	}
	keepSpawnRecord(mapName, ".sql", res.SQL)
	return res, vmangos.ApplySQL(server, res.SQL)
}

// A refused or unsent batch stays pending in the editor. Only reject the bridge
// call when the reducer might have committed, so the editor reloads before retrying.
func lyraSpawnResult(res vmangos.Result, err error) (vmangos.Result, error) {
	if err == nil {
		return res, nil
	}
	// The reducer argument is recorded before dialing. A failed connection
	// cannot have delivered it, even when the dial went through a proxy.
	var op *net.OpError
	var dns *net.DNSError
	if errors.As(err, &op) && (op.Op == "dial" || op.Op == "proxyconnect") || errors.As(err, &dns) {
		return vmangos.Result{Live: true, SpawnRefused: "The Realm is not reachable. Your spawn edits are still pending. Check the connection and save again."}, nil
	}
	// Validation and both lookups precede the reducer. After that, a proxy's
	// 502 or 504, like a read timeout, can hide a successful write.
	var response *stdb.HTTPError
	if res.SQL == "" || errors.As(err, &response) && (response.StatusCode < 500 || response.StatusCode == stdb.ReducerFailedStatus) {
		return vmangos.Result{Live: true, SpawnRefused: err.Error()}, nil
	}
	return res, err
}

// keepSpawnRecord keeps what a spawn save ran in <user cache>/Meld/spawn-sql; nothing for none.
func keepSpawnRecord(mapName, ext, text string) {
	if text == "" {
		return
	}
	if cache, err := os.UserCacheDir(); err == nil {
		dir := filepath.Join(cache, "Meld", "spawn-sql")
		if os.MkdirAll(dir, 0o755) == nil {
			_ = os.WriteFile(filepath.Join(dir, time.Now().Format("20060102-150405")+"-"+mapName+ext), []byte(text), 0o644)
		}
	}
}
