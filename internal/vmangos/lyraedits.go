package vmangos

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"Meld/internal/lyracore"
	"Meld/internal/stdb"
)

// The limits of one operator_apply_spawn_edits call (LyraCore's docs/operator-content-api.md).
const (
	lyraMaxEdits     = 256
	lyraMaxWaypoints = 4096
	lyraMaxPatrol    = 256
)

// lyraPlacement is the Module's CreatureSpawnPlacement.
type lyraPlacement struct {
	MapID        uint32    `json:"map_id"`
	X            float32   `json:"x"`
	Y            float32   `json:"y"`
	Z            float32   `json:"z"`
	Orientation  float32   `json:"orientation"`
	MovementType uint8     `json:"movement_type"`
	RespawnSecs  uint32    `json:"respawn_secs"`
	Rest         *struct{} `json:"rest"` // null keeps the spawn's rest values.
}

// lyraObjectFields is the Module's GameObjectSpawnFields.
type lyraObjectFields struct {
	TemplateEntry uint32  `json:"template_entry"`
	MapID         uint32  `json:"map_id"`
	X             float32 `json:"x"`
	Y             float32 `json:"y"`
	Z             float32 `json:"z"`
	Orientation   float32 `json:"orientation"`
	State         uint8   `json:"state"`
	Rotation0     float32 `json:"rotation_0"`
	Rotation1     float32 `json:"rotation_1"`
	Rotation2     float32 `json:"rotation_2"`
	Rotation3     float32 `json:"rotation_3"`
}

// lyraPoint is the Module's WaypointPoint.
type lyraPoint struct {
	WaitMs      uint32  `json:"wait_ms"`
	Orientation float32 `json:"orientation"`
	WanderYD    float32 `json:"wander_yd"`
	ScriptID    uint32  `json:"script_id"`
	SourcePoint uint32  `json:"source_point"`
	X           float32 `json:"x"`
	Y           float32 `json:"y"`
	Z           float32 `json:"z"`
}

// lyraEdit is one SpawnEdit of the Module: an object with the variant's name as its one key.
type lyraEdit map[string]any

// ApplyLyraSpawnEdits writes a region's spawn edits into a LyraCore realm through its
// operator_apply_spawn_edits reducer. Only patrols that need a newly allocated guid
// require a second transaction. A failure there must never replay the first one.
func ApplyLyraSpawnEdits(realm *lyracore.Realm, dataDir, mapName string, x, y, size int, edits []SpawnEdit) (Result, error) {
	if err := checkRegion(x, y, size); err != nil {
		return Result{}, err
	}
	mapID, err := clientMapID(dataDir, mapName)
	if err != nil {
		return Result{}, err
	}
	list := make([]Edit, 0, len(edits))
	objects := map[uint64]bool{}
	for _, e := range edits {
		ed := Edit{Spawn: serverSpawn(e.Spawn, mapID, x, y), Created: e.Created, Deleted: e.Deleted}
		if e.Original != nil {
			o := serverSpawn(*e.Original, mapID, x, y)
			ed.Original = &o
		}
		if ed.Spawn.Kind == GameObject && !ed.Created && !ed.Deleted {
			objects[lyracore.ObjectGUID(ed.Spawn.GUID)] = true
		}
		list = append(list, ed)
	}
	// An update writes every field of the object, so the ones Meld doesn't edit keep the realm's.
	states := map[int]uint8{}
	err = lyraLookup(realm.DB, realm.Database, "game_gameobject", "guid", objects, func(r *stdb.Row) {
		states[lyracore.LowGUID(r.Uint("guid"))] = uint8(r.Uint("state"))
	})
	if err != nil {
		return Result{}, err
	}
	ops, res, err := lyraEdits(list, states)
	if err != nil || len(ops) == 0 {
		return res, err
	}
	// The reducer returns no ids. Remember existing guids before the create so even
	// another creature of the same entry in the same spot cannot inherit the patrol.
	var creates []Spawn
	entries := map[uint64]bool{}
	for _, e := range list {
		s := e.Spawn
		if s.Kind != Creature || e.Deleted || s.Map > MaxGameMap || (!e.Created && s.GUID <= 0) || !createsLyraCreature(e) {
			continue
		}
		creates = append(creates, s)
		if len(s.Path) > 0 {
			entries[uint64(s.Entry)] = true
		}
	}
	before := map[uint64]bool{}
	if err := lyraLookup(realm.DB, realm.Database, "game_creature_spawn", "entry", entries, func(r *stdb.Row) {
		before[r.Uint("guid")] = true
	}); err != nil {
		return Result{}, err
	}
	if err := callLyraSpawns(realm, ops, &res); err != nil || len(entries) == 0 {
		return res, err
	}

	// Ids are allocated in reducer order. A deleted high id can be reused in the same call.
	for _, op := range ops {
		if guid, ok := op["deleteCreature"].(uint64); ok {
			delete(before, guid)
		}
	}
	sort.SliceStable(creates, func(i, j int) bool { return creates[i].GUID < creates[j].GUID })
	patrols, err := newLyraPatrols(realm, creates, entries, before)
	if err != nil {
		res.PatrolError = err.Error()
	} else if err := callLyraSpawns(realm, patrols, &res); err != nil {
		res.PatrolError = err.Error()
		for _, s := range creates {
			if len(s.Path) > 0 {
				res.PatrolGUIDs = append(res.PatrolGUIDs, s.GUID)
			}
		}
	}
	return res, nil
}

// Match the new rows by entry and placement. For coincident creates the Module
// allocates consecutive spawn ids in call order. Never guess on a concurrent create.
func newLyraPatrols(realm *lyracore.Realm, creates []Spawn, entries, before map[uint64]bool) ([]lyraEdit, error) {
	type spot struct {
		entry     uint32
		placement lyraPlacement
	}
	found := map[spot][]int{}
	err := lyraLookup(realm.DB, realm.Database, "game_creature_spawn", "entry", entries, func(r *stdb.Row) {
		guid := r.Uint("guid")
		if before[guid] || r.Uint("instance_id") != 0 || r.Uint("source_guid") != 0 {
			return
		}
		key := spot{uint32(r.Uint("entry")), lyraPlacement{
			MapID: uint32(r.Uint("map_id")), X: float32(r.Float("x")), Y: float32(r.Float("y")), Z: float32(r.Float("z")),
			Orientation: float32(r.Float("orientation")), MovementType: uint8(r.Uint("movement_type")), RespawnSecs: uint32(r.Uint("respawn_secs")),
		}}
		found[key] = append(found[key], lyracore.LowGUID(guid))
	})
	if err != nil {
		return nil, err
	}
	wanted := map[spot]int{}
	for _, s := range creates {
		if entries[uint64(s.Entry)] {
			wanted[spot{uint32(s.Entry), lyraCreature(s, true)}]++
		}
	}
	for key, n := range wanted {
		ids := found[key]
		if len(ids) != n {
			return nil, fmt.Errorf("could not identify the new guid for creature %d", key.entry)
		}
		sort.Ints(ids)
	}
	var ops []lyraEdit
	for i, s := range creates {
		if !entries[uint64(s.Entry)] {
			continue
		}
		k := spot{uint32(s.Entry), lyraCreature(s, true)}
		ids := found[k]
		creates[i].GUID = ids[0]
		found[k] = ids[1:]
		if len(s.Path) > 0 {
			ops = append(ops, lyraPatrol(ids[0], s.Path))
		}
	}
	return ops, nil
}

func callLyraSpawns(realm *lyracore.Realm, ops []lyraEdit, res *Result) error {
	b, err := json.Marshal(ops)
	if err != nil {
		return err
	}
	if res.SQL == "" {
		res.SQL = string(b)
	} else {
		res.SQL = "[" + res.SQL + "," + string(b) + "]"
	}
	err = realm.DB.Call(realm.Database, "operator_apply_spawn_edits", ops)
	var response *stdb.HTTPError
	if errors.As(err, &response) {
		switch response.StatusCode {
		case stdb.ReducerFailedStatus:
			return fmt.Errorf("realm refused the spawn batch: %w", err)
		case http.StatusBadRequest:
			return fmt.Errorf("invalid spawn edits (HTTP 400). Check that Meld and the Realm use matching versions: %w", err)
		}
	}
	return err
}

func createsLyraCreature(e Edit) bool {
	return e.Created || e.Original != nil && e.Original.Entry != e.Spawn.Entry
}

// lyraEdits turns spawn edits, in the server's coordinates, into the Module's SpawnEdits. states
// are the realm's state of the changed game objects, by guid. It refuses a list over one call's
// limits rather than split it, since one call is one transaction.
func lyraEdits(edits []Edit, states map[int]uint8) ([]lyraEdit, Result, error) {
	sorted := append([]Edit(nil), edits...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Spawn.GUID < sorted[j].Spawn.GUID })
	var ops []lyraEdit
	var res Result
	res.Live = true
	waypoints := 0
	for _, e := range sorted {
		s := e.Spawn
		name := label(s)
		if !e.Created && s.GUID >= 1<<48 {
			return nil, Result{}, fmt.Errorf("%s still has a temporary guid. Reload the region", name)
		}
		if s.Map > MaxGameMap || (!e.Created && s.GUID <= 0) {
			res.Skipped = append(res.Skipped, name+": not on a map the realm has")
			continue
		}
		if e.Deleted {
			if e.Created {
				continue
			}
			if s.Kind == Creature {
				ops = append(ops, lyraEdit{"deleteCreature": lyracore.CreatureGUID(s.GUID)})
			} else {
				ops = append(ops, lyraEdit{"deleteGameObject": lyracore.ObjectGUID(s.GUID)})
			}
			res.Deleted++
			continue
		}
		res.Skipped = append(res.Skipped, lyraUnsupported(e)...)
		if s.Kind == GameObject {
			fields := lyraObject(s, 1)
			if e.Created {
				ops = append(ops, lyraEdit{"createGameObject": fields})
				res.Added++
			} else {
				fields.State = states[s.GUID]
				ops = append(ops, lyraEdit{"updateGameObject": map[string]any{"guid": lyracore.ObjectGUID(s.GUID), "fields": fields}})
				res.Changed++
			}
			continue
		}
		// A creature guid holds its entry, so another creature in its place is a new spawn.
		create := createsLyraCreature(e)
		if create && !e.Created {
			res.Skipped = append(res.Skipped, name+": changing the creature drops event links, formation, addon values and the respawn range")
			ops = append(ops, lyraEdit{"deleteCreature": lyracore.CreatureGUID(s.GUID)})
		}
		if s.RespawnMin < 0 || s.RespawnMin > math.MaxUint32 {
			return nil, Result{}, fmt.Errorf("%s: invalid respawn delay %d", name, s.RespawnMin)
		}
		place := lyraCreature(s, create)
		if create && s.MovementType == 3 {
			movement := "idle"
			if place.MovementType == 2 {
				movement = "waypoint"
			}
			res.Skipped = append(res.Skipped, name+": new creatures cannot use cyclic movement (using "+movement+" movement instead)")
		}
		// Changing the minimum clears a stored maximum even with rest: null.
		// Preserve both ends of an imported range. Zero is valid on existing rows.
		if !create && e.Original != nil && e.Original.RespawnMax != 0 {
			place.RespawnSecs = uint32(e.Original.RespawnMin)
		}
		if create {
			ops = append(ops, lyraEdit{"createCreature": map[string]any{"entry": uint32(s.Entry), "placement": place}})
		} else {
			ops = append(ops, lyraEdit{"updateCreature": map[string]any{"guid": lyracore.CreatureGUID(s.GUID), "placement": place}})
		}
		if e.Created {
			res.Added++
		} else {
			res.Changed++
		}
		var was []PathPoint
		if e.Original != nil && !create {
			was = e.Original.Path
		}
		if samePath(s.Path, was) {
			continue
		}
		if len(s.Path) > lyraMaxPatrol {
			return nil, Result{}, fmt.Errorf("%s: a patrol holds at most %d waypoints", name, lyraMaxPatrol)
		}
		waypoints += len(s.Path)
		if !create {
			ops = append(ops, lyraPatrol(s.GUID, s.Path))
		}
	}
	if len(ops) > lyraMaxEdits || waypoints > lyraMaxWaypoints {
		return nil, Result{}, fmt.Errorf("%d edits with %d waypoints is over the realm's %d edits and %d waypoints a save; save fewer spawns at a time",
			len(ops), waypoints, lyraMaxEdits, lyraMaxWaypoints)
	}
	return ops, res, nil
}

func lyraPatrol(guid int, path []PathPoint) lyraEdit {
	points := make([]lyraPoint, len(path))
	for i, p := range path {
		points[i] = lyraPoint{WaitMs: uint32(p.WaitMs), Orientation: float32(p.O), WanderYD: float32(p.WanderDistance),
			ScriptID: uint32(p.ScriptID), SourcePoint: p.SourcePoint, X: float32(p.X), Y: float32(p.Y), Z: float32(p.Z)}
	}
	return lyraEdit{"setCreatureWaypoints": map[string]any{"guid": lyracore.CreatureGUID(guid), "points": points}}
}

// Use the same placement for the write and for matching its new guid to a patrol.
// The Realm accepts cyclic movement only on an update to an already cyclic row.
func lyraCreature(s Spawn, create bool) lyraPlacement {
	move := s.MovementType
	if create && move == 3 {
		move = 0
		if len(s.Path) > 0 {
			move = 2
		}
	}
	if move < 0 || move > 3 {
		move = 0
	}
	return lyraPlacement{MapID: uint32(s.Map), X: float32(s.X), Y: float32(s.Y), Z: float32(s.Z), Orientation: float32(s.O),
		MovementType: uint8(move), RespawnSecs: uint32(s.RespawnMin)}
}

func lyraObject(s Spawn, state uint8) lyraObjectFields {
	q := quaternion(s)
	return lyraObjectFields{TemplateEntry: uint32(s.Entry), MapID: uint32(s.Map), X: float32(s.X), Y: float32(s.Y), Z: float32(s.Z),
		Orientation: float32(s.O), State: state, Rotation0: float32(q[0]), Rotation1: float32(q[1]), Rotation2: float32(q[2]), Rotation3: float32(q[3])}
}

// lyraWanderYD is how far a creature Meld creates wanders: its row stores 0, for which the realm
// uses its own radius (WANDER_RADIUS in module/src/creatures/ai.rs).
const lyraWanderYD = 6

// lyraUnsupported names spawn changes Meld cannot write to a LyraCore realm.
func lyraUnsupported(e Edit) []string {
	s, orig := e.Spawn, e.Original
	var out []string
	note := func(what string) {
		out = append(out, fmt.Sprintf("%s: Meld cannot save its %s on a LyraCore realm", label(s), what))
	}
	// An area paste can carry a range even when the Operator never edited it.
	if e.Created && s.Kind == Creature && s.RespawnMax != 0 && s.RespawnMax != s.RespawnMin {
		note("copied respawn range (only the minimum is sent)")
	}
	if e.Created && s.Kind == GameObject && s.RespawnMax != 0 {
		note("respawn time (its template's is used)")
	}
	// The Original of a brushed or pasted spawn already holds its wander distance.
	if e.Created && s.Kind == Creature && s.MovementType == 1 && math.Abs(s.WanderDistance-lyraWanderYD) > 1e-3 {
		note(fmt.Sprintf("wander distance (the realm uses %d yards)", lyraWanderYD))
	}
	if orig == nil {
		return out
	}
	if s.Entry == orig.Entry && math.Abs(s.Scale-orig.Scale) > 1e-3 {
		note("scale")
	}
	if s.Kind != Creature {
		if !e.Created && (s.RespawnMin != orig.RespawnMin || s.RespawnMax != orig.RespawnMax) {
			note("game object respawn time")
		}
		return out
	}
	if !e.Created && (s.RespawnMax != orig.RespawnMax || (orig.RespawnMax != 0 && s.RespawnMin != orig.RespawnMin)) {
		note("respawn range")
	}
	if s.Display != orig.Display || s.Equipment != orig.Equipment || s.StandState != orig.StandState || s.EmoteState != orig.EmoteState || s.SheathState != orig.SheathState {
		note("look (display, equipment or pose)")
	}
	if !e.Created && math.Abs(s.WanderDistance-orig.WanderDistance) > 1e-3 {
		note("wander distance")
	}
	if s.Leader != orig.Leader || s.FollowDist != orig.FollowDist || s.FollowAngle != orig.FollowAngle {
		note("formation")
	}
	if s.Pool != orig.Pool {
		note("pool")
	}
	return out
}

// A realm's templates, read once per realm and client, under templatesMu.
var (
	lyraCreatures = map[string][]CreatureTemplate{}
	lyraObjects   = map[string][]ObjectTemplate{}
)

// ListLyraCreatureTemplates lists every creature template of a LyraCore realm, dressed in its
// display, as ListCreatureTemplates does a world database's. LyraCore has no equipment templates.
func ListLyraCreatureTemplates(realm *lyracore.Realm, dataDir string) ([]CreatureTemplate, error) {
	key := realm.DB.URL + "|" + realm.Database + "|" + dataDir
	templatesMu.Lock()
	defer templatesMu.Unlock()
	if c, ok := lyraCreatures[key]; ok {
		return c, nil
	}
	tables, err := cachedModelTables(dataDir)
	if err != nil {
		return nil, err
	}
	tab, err := realm.DB.Query(realm.Database, "SELECT * FROM game_creature_template")
	if err != nil {
		return nil, err
	}
	var out []CreatureTemplate
	err = tab.Each(func(r *stdb.Row) error {
		c := CreatureTemplate{
			Entry: int(r.Uint("entry")), Name: r.String("name"), Subname: r.String("subname"),
			LevelMin: int(r.Uint("level")), Faction: int(r.Uint("faction_template")), NPCFlags: int(r.Uint("npc_flags")),
			Rank: int(r.Uint("rank")), Type: int(r.Uint("creature_type")), Display: int(r.Uint("display_id")), Scale: float32(r.Float("scale")),
		}
		c.LevelMax = max(int(r.Uint("max_level")), c.LevelMin)
		if c.Scale <= 0 {
			c.Scale = 1
		}
		look := tables.creatureLook(uint32(c.Display), gear{sheath: sheathMelee})
		// Realm scales already include the client display scale.
		c.Model, c.Look, c.DisplayScale = look.model, look.look.Query(), 1
		out = append(out, c)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Entry < out[j].Entry
	})
	lyraCreatures[key] = out
	return out, nil
}

// ListLyraObjectTemplates lists every game object template of a LyraCore realm with its model.
func ListLyraObjectTemplates(realm *lyracore.Realm, dataDir string) ([]ObjectTemplate, error) {
	key := realm.DB.URL + "|" + realm.Database + "|" + dataDir
	templatesMu.Lock()
	defer templatesMu.Unlock()
	if o, ok := lyraObjects[key]; ok {
		return o, nil
	}
	tables, err := cachedModelTables(dataDir)
	if err != nil {
		return nil, err
	}
	tab, err := realm.DB.Query(realm.Database, "SELECT * FROM game_gameobject_template")
	if err != nil {
		return nil, err
	}
	var out []ObjectTemplate
	err = tab.Each(func(r *stdb.Row) error {
		o := ObjectTemplate{Entry: int(r.Uint("entry")), Name: r.String("name"), Type: int(r.Uint("type_id")),
			Display: int(r.Uint("display_id")), Size: float32(r.Float("size"))}
		if o.Size <= 0 {
			o.Size = 1
		}
		o.Model = tables.objectModel(uint32(o.Display))
		out = append(out, o)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Entry < out[j].Entry
	})
	lyraObjects[key] = out
	return out, nil
}

// SearchLyraCreatures lists up to limit creature templates of a LyraCore realm whose name has text
// in it (or whose entry it is), as SearchCreatures does a world database's.
func SearchLyraCreatures(realm *lyracore.Realm, dataDir, text string, limit int) ([]CreatureTemplate, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	all, err := ListLyraCreatureTemplates(realm, dataDir)
	if err != nil {
		return nil, err
	}
	entry, err := strconv.Atoi(text)
	isEntry := err == nil
	lower := strings.ToLower(text)
	var out []CreatureTemplate
	for _, c := range all {
		if len(out) >= max(limit, 1) {
			break
		}
		if (isEntry && c.Entry == entry) || strings.Contains(strings.ToLower(c.Name), lower) {
			out = append(out, c)
		}
	}
	return out, nil
}
