import type { Engine } from './Engine'
import type { MapDocument } from './MapDocument'
import type { vmangos } from '../wails/models'
import { LoadSpawns } from '../wails/App'
import { spawnKey } from '../world/spawnKey'
import { syncSpawnUi } from '../world/spawnEdits'
import { fromServer, toServer } from '../wow/format'

type Region = [map: string, x: number, y: number, size: number]

/** After a committed create, retry a failed reload before sending anything else. */
const reloads = new WeakMap<MapDocument, () => Promise<void>>()

export async function retrySpawnReload(doc: MapDocument) {
	await reloads.get(doc)?.()
}

const newCreature = (e: vmangos.SpawnEdit) => !e.deleted && e.spawn.kind !== 'object' && (e.created || (e.original && e.original.entry !== e.spawn.entry))

/** Reattach failed patrols as edits against the newly allocated guids, never as creates. */
function pendingPatrols(write: vmangos.SpawnEdit[], rows: vmangos.WorldSpawn[], result: vmangos.Result, known: Set<number>, [, x, y]: Region) {
	if (!result.patrolError) return []
	const paths = write.filter((e) => newCreature(e) && e.spawn.waypoints?.length).sort((a, b) => a.spawn.guid - b.spawn.guid)
	return paths.map(({ spawn }, i) => {
		const guid = result.patrolGuids?.[i]
		// If the guid read failed, only accept a unique new placement. Account for the
		// float32 conversion at each end of the editor -> server -> editor round trip.
		const f = Math.fround
		const server = toServer(f(spawn.x), f(spawn.z), x, y)
		const expected = fromServer(f(server.x), f(server.y), x, y)
		const candidates = rows.filter((s) => {
			if (s.kind === 'object' || s.entry !== spawn.entry) return false
			if (guid) return s.guid === guid
			return !known.has(s.guid) && s.movementType === spawn.movementType && f(s.x) === f(expected.x) && f(s.z) === f(expected.z) && f(s.y) === f(spawn.y) && f(s.orientation) === f(spawn.orientation)
		})
		if (candidates.length !== 1) throw new Error(`Cannot identify the new guid for creature ${spawn.entry}. The path is still in the editor.`)
		return { row: candidates[0], waypoints: spawn.waypoints }
	})
}

/** Await the read so it cannot overwrite the save message or race the next save. */
export async function finishSpawnSave(engine: Engine, doc: MapDocument, region: Region, write: vmangos.SpawnEdit[], kept: vmangos.SpawnEdit[], result: vmangos.Result) {
	const layer = doc.spawnLayer
	if (!result.live || !(result.added || write.some(newCreature))) {
		const keys = kept.length ? write.map((e) => spawnKey(e.spawn)) : undefined
		if (doc === engine.activeDocument()) engine.markSpawnsSaved(keys)
		else layer.markSaved(keys)
		return
	}
	const known = new Set(result.patrolError && !result.patrolGuids ? layer.spawns.filter((s) => s.kind !== 'object').map((s) => s.guid) : [])
	const reload = async () => {
		try {
			const rows = (await LoadSpawns(...region)) ?? []
			const pending = pendingPatrols(write, rows, result, known, region)
			if (new Set(pending.map((p) => p.row)).size !== pending.length) throw new Error('Two patrols matched the same creature.')
			// Until this point a failed read leaves the layer intact. Only now retire the old keys.
			layer.markSaved(write.map((e) => spawnKey(e.spawn)))
			const remaining = layer.edits()
			engine.setSpawns(doc, rows, true)
			layer.batch(() => {
				// setSpawns keeps additions. Restore unchecked changes and deletes as well.
				for (const e of remaining) {
					if (e.created) continue
					const row = layer.get(spawnKey(e.spawn))
					if (!row) continue
					if (e.deleted) layer.remove(row)
					else {
						layer.touch(row)
						Object.assign(row, e.spawn)
						layer.refresh(row)
					}
				}
				for (const { row, waypoints } of pending) {
					layer.touch(row)
					row.waypoints = waypoints
					layer.refresh(row)
				}
			})
			if (doc === engine.activeDocument()) syncSpawnUi(layer, true)
			reloads.delete(doc)
		} catch (err) {
			throw new Error(`The realm saved the spawns. Save Spawns again to retry the reload. ${result.patrolError ?? ''} ${err} ${result.skipped?.join('. ') ?? ''}`)
		}
	}
	reloads.set(doc, reload)
	await reload()
}
