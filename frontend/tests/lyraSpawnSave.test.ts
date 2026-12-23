import './runes.ts'
import { test } from 'bun:test'
import assert from 'node:assert/strict'
import type { Engine } from '../src/lib/engine/Engine'
import type { MapDocument } from '../src/lib/engine/MapDocument'
import type { vmangos } from '../src/lib/wails/models'

const { saveSpawns } = await import('../src/lib/io/compile.ts')
const { editor, ui, setStatus } = await import('../src/lib/state/editor.svelte.ts')
const { SpawnLayer } = await import('../src/lib/world/SpawnLayer.ts')
const { newWaypoint, spawnChange, withPoint } = await import('../src/lib/world/spawnEdits.ts')

const creature = (guid: number, entry: number) => ({ kind: 'monster', guid, entry, x: 1, y: 2, z: 3, orientation: 0, model: '', waypoints: [], leader: 0, pool: 0 }) as Partial<vmangos.WorldSpawn> as vmangos.WorldSpawn

test('a refused batch remains pending and a failed follow-up retries only the patrol against the new guid', async () => {
	const layer = new SpawnLayer()
	const old = creature(10, 100)
	const original = { ...newWaypoint(1, 2, 3), waitMs: 200, scriptId: 7, sourcePoint: 9 }
	old.waypoints = [original]
	layer.set([old, creature(20, 200)])
	spawnChange(layer, 'monster/10', { entry: 101 }, 'Change creature')
	spawnChange(layer, 'monster/20', { x: 4 }, 'Move')
	const doc = { spawnLayer: layer, leftOut: new Set<string>() } as Partial<MapDocument> as MapDocument
	const engine = {
		activeDocumentId: () => 1,
		activeDocument: () => doc,
		spawnEdits: () => layer.edits(),
		markSpawnsSaved: (keys?: Iterable<string>) => layer.markSaved(keys),
		setSpawns: (_doc: MapDocument, rows: vmangos.WorldSpawn[]) => layer.set(rows, true),
	} as Partial<Engine> as Engine
	const g = globalThis as Record<string, unknown>
	const previous = { go: g.go, region: editor.regionBlock, map: editor.regionMap, spawns: editor.spawns, status: ui.status, changes: ui.spawnChanges }
	const batches: vmangos.SpawnEdit[][] = []
	let reads = 0
	const App = {
		ApplySpawnEdits: async (_map: string, _x: number, _y: number, _size: number, edits: vmangos.SpawnEdit[]) => {
			batches.push(edits)
			if (batches.length === 1) throw new Error('spawn edit 1: object belongs to a pool')
			if (edits.some((e) => e.created)) return { live: true, added: 1, changed: 0, deleted: 0, patrolError: 'guid read failed' }
			const result = { live: true, added: 0, changed: 1, deleted: 0 }
			return batches.length === 2 ? { ...result, patrolError: 'bad facing', patrolGuids: [30], skipped: ['event links, formation, addon values'] } : result
		},
		LoadSpawns: async () => {
			reads++
			if (reads === 2) throw new Error('offline')
			const rows = [creature(30, 101), creature(20, 200)]
			if (reads > 2) rows.push(creature(50, 200))
			return rows
		},
	}
	try {
		g.go = { main: { App } }
		editor.regionBlock = { x: 32, y: 32, size: 1 }
		editor.regionMap = 'Azeroth'
		await saveSpawns(engine)
		assert.match(ui.status, /spawn edit 1: object belongs to a pool/)
		assert.equal(reads, 0)
		assert.equal(layer.editCount(), 2)
		doc.leftOut.add('spawn:monster/20')
		await saveSpawns(engine)
		assert.match(ui.status, /pending.*bad facing.*event links/)
		assert.equal(reads, 1)
		assert.equal(layer.get('monster/10'), undefined)
		assert.equal(layer.get('monster/20')?.x, 4)
		assert.equal(layer.editCount(), 2)
		await saveSpawns(engine)
		assert.equal(batches[2].length, 1)
		const retry = batches[2][0]
		assert.equal(retry.created, false)
		assert.equal(retry.spawn.guid, 30)
		assert.equal(retry.original?.entry, 101)
		assert.deepEqual(retry.original?.waypoints, [])
		assert.deepEqual(retry.spawn.waypoints, [original])
		assert.equal(layer.editCount(), 1)

		// If both the guid read and the region reload failed, a retry must reload
		// before writing. An older creature at the same spot must keep its own path.
		layer.add({ ...creature(40, 200), waypoints: [original] })
		await saveSpawns(engine)
		assert.match(ui.status, /retry the reload.*offline/)
		assert.equal(layer.editCount(), 2)
		await saveSpawns(engine)
		assert.equal(reads, 3)
		assert.equal(batches[4].length, 1)
		assert.equal(batches[4][0].created, false)
		assert.equal(batches[4][0].spawn.guid, 50)
		assert.deepEqual(batches[4][0].spawn.waypoints, [original])
		assert.equal(layer.editCount(), 1)
	} finally {
		g.go = previous.go
		editor.regionBlock = previous.region
		editor.regionMap = previous.map
		editor.spawns = previous.spawns
		ui.spawnChanges = previous.changes
		setStatus(previous.status, 0)
		layer.dispose()
	}
})

test('inserting, moving and deleting patrol points keep arrival actions with each point', () => {
	const a = { ...newWaypoint(1, 2, 3), waitMs: 10, sourcePoint: 8, orientation: 1.5, wanderDistance: 3, scriptId: 7 }
	const b = { ...a, sourcePoint: 12, waitMs: 20 }
	const inserted = withPoint([a, b], 1, newWaypoint(4, 5, 6), true)
	const moved = withPoint(inserted, 2, { ...inserted[2], x: 10 })
	assert.deepEqual(withPoint(moved, 0, null), [newWaypoint(4, 5, 6), { ...b, x: 10 }])
})
