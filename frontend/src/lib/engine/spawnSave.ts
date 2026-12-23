import type { Engine } from './Engine'
import type { MapDocument } from './MapDocument'
import type { vmangos } from '../wails/models'
import { ApplySpawnEdits, LoadSpawns } from '../wails/App'
import { spawnKey } from '../world/spawnKey'
import { syncSpawnUi } from '../world/spawnEdits'
import { fromServer, toServer } from '../wow/format'

type Region = [map: string, x: number, y: number, size: number]

const newCreature = (e: vmangos.SpawnEdit) => !e.deleted && e.spawn.kind !== 'object' && (e.created || (e.original && e.original.entry !== e.spawn.entry))

/** Reattach failed patrols as edits against the newly allocated guids, never as creates. */
function pendingPatrols(write: vmangos.SpawnEdit[], rows: vmangos.WorldSpawn[], result: vmangos.Result | undefined, known: Set<number>, [, x, y]: Region) {
	if (result && !result.patrolError) return []
	const paths = write.filter((e) => newCreature(e) && e.spawn.waypoints?.length).sort((a, b) => a.spawn.guid - b.spawn.guid)
	return paths.flatMap(({ spawn }, i) => {
		const guid = result?.patrolGuids?.[i]
		// If the guid read failed, only accept a unique new placement. Account for the
		// float32 conversion at each end of the editor -> server -> editor round trip.
		const f = Math.fround
		const server = toServer(f(spawn.x), f(spawn.z), x, y)
		const expected = fromServer(f(server.x), f(server.y), x, y)
		// A copied cyclic creature with a path is created with waypoint movement.
		const movement = spawn.movementType === 3 ? 2 : spawn.movementType
		const candidates = rows.filter((s) => {
			if (s.kind === 'object' || s.entry !== spawn.entry) return false
			if (guid) return s.guid === guid
			return !known.has(s.guid) && s.movementType === movement && f(s.x) === f(expected.x) && f(s.z) === f(expected.z) && f(s.y) === f(spawn.y) && f(s.orientation) === f(spawn.orientation)
		})
		// With no response, the create itself may never have happened. Name
		// unconfirmed edits below, without guessing a guid or replaying a create.
		if (!result && (candidates.length !== 1 || candidates[0].waypoints?.length)) return []
		if (candidates.length !== 1) throw new Error(`Cannot identify the new guid for creature ${spawn.entry}. The path is still in the editor.`)
		return [{ row: candidates[0], waypoints: spawn.waypoints }]
	})
}

function describe(e: vmangos.SpawnEdit) {
	const s = e.spawn
	return `${e.deleted ? 'delete' : e.created ? 'add' : 'change'} ${s.name || s.kind} (entry ${s.entry}, guid ${s.guid})`
}

/** One Realm save owns the layer until it knows the rows the Realm kept. A retry
 * only reads, even if the connection broke after the reducer committed. */
export async function saveRealmSpawns(engine: Engine, doc: MapDocument, region: Region, write: vmangos.SpawnEdit[], kept: vmangos.SpawnEdit[]) {
	const layer = doc.spawnLayer
	if (layer.realmSave) {
		if (layer.realmSave.retry) return layer.realmSave.retry()
		throw new Error('Saving to the Realm')
	}
	const save: { retry?: () => Promise<string> } = {}
	layer.realmSave = save
	let result: vmangos.Result | undefined
	let message: string
	try {
		result = await ApplySpawnEdits(...region, write)
		const skipped = result.skipped?.length ? ` Not written: ${result.skipped.join('; ')}.` : ''
		const counts = `${result.added} added, ${result.changed} changed, ${result.deleted} deleted.${skipped}`
		message = result.patrolError ? `Spawns saved, but new patrols are pending. Save Spawns again to retry. ${result.patrolError} ${counts}` : `Saved spawns to the realm, live now: ${counts}`
	} catch (err) {
		message = `No confirmation from the Realm (${err}). Check these edits before trying again: ${write.map(describe).join(', ')}.`
	}
	if (layer.realmSave !== save) throw new Error('The region was closed or the Realm changed during save.')
	if (result?.spawnRefused) {
		layer.realmSave = null
		throw new Error(result.spawnRefused)
	}

	const known = new Set(layer.spawns.filter((s) => s.kind !== 'object').map((s) => s.guid))
	const reload = async (): Promise<string> => {
		delete save.retry
		try {
			const rows = (await LoadSpawns(...region)) ?? []
			if (layer.realmSave !== save) throw new Error('The region was closed or the Realm changed during reload.')
			const pending = pendingPatrols(write, rows, result, known, region)
			if (new Set(pending.map((p) => p.row)).size !== pending.length) throw new Error('Two patrols matched the same creature.')
			layer.realmSave = null
			doc.history.forgetSpawns(doc === engine.activeDocument())
			engine.setSpawns(doc, rows)
			const missing: string[] = []
			layer.batch(() => {
				for (const e of kept) {
					if (e.created) {
						layer.add(e.spawn, e.original ?? e.spawn)
						continue
					}
					const row = layer.get(spawnKey(e.spawn))
					if (!row) missing.push(describe(e))
					else if (e.deleted) layer.remove(row)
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
			if (missing.length) message += ` Missing after reload: ${missing.join(', ')}.`
			if (!result && pending.length) message += ' Patrols are still pending.'
			return message
		} catch (err) {
			if (layer.realmSave !== save) throw err
			save.retry = reload
			throw new Error(`Save Spawns again to retry the reload. ${err}. ${message}`)
		}
	}
	return reload()
}
