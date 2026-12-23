import './runes.ts'
import { test } from 'bun:test'
import assert from 'node:assert/strict'
import type { Engine } from '../src/lib/engine/Engine'
import type { MapDocument } from '../src/lib/engine/MapDocument'
import type { vmangos } from '../src/lib/wails/models'

const { saveSpawns } = await import('../src/lib/io/compile.ts')
const { editor, ui, setStatus } = await import('../src/lib/state/editor.svelte.ts')
const { SpawnLayer } = await import('../src/lib/world/SpawnLayer.ts')
const { History } = await import('../src/lib/state/history.ts')
const { newWaypoint, spawnAdd, spawnDelete, spawnChange, withPoint } = await import('../src/lib/world/spawnEdits.ts')

const creature = (guid: number, entry: number) => ({ kind: 'monster', guid, entry, x: 1, y: 2, z: 3, orientation: 0, model: '', waypoints: [], leader: 0, pool: 0 }) as Partial<vmangos.WorldSpawn> as vmangos.WorldSpawn

function fixture(layer: InstanceType<typeof SpawnLayer>, App: object) {
	const doc = { history: new History(() => layer.canEdit()), spawnLayer: layer, leftOut: new Set<string>() } as Partial<MapDocument> as MapDocument
	const engine = {
		activeDocumentId: () => 1,
		activeDocument: () => doc,
		spawnEdits: () => layer.edits(),
		markSpawnsSaved: (keys?: Iterable<string>) => layer.markSaved(keys),
		setSpawns: (_doc: MapDocument, rows: vmangos.WorldSpawn[]) => layer.set(rows),
	} as Partial<Engine> as Engine
	const g = globalThis as Record<string, unknown>
	const previous = { go: g.go, realm: ui.realm, region: editor.regionBlock, map: editor.regionMap, spawns: editor.spawns, status: ui.status, changes: ui.spawnChanges }
	ui.realm = true
	g.go = { main: { App } }
	editor.regionBlock = { x: 32, y: 32, size: 1 }
	editor.regionMap = 'Azeroth'
	return {
		doc,
		engine,
		restore: () => {
			ui.realm = previous.realm
			if (previous.go === undefined) delete g.go
			else g.go = previous.go
			editor.regionBlock = previous.region
			editor.regionMap = previous.map
			editor.spawns = previous.spawns
			ui.spawnChanges = previous.changes
			setStatus(previous.status, 0)
			layer.dispose()
		},
	}
}

test('a refused batch remains pending and a failed follow-up retries only the patrol against the new guid', async () => {
	const layer = new SpawnLayer()
	const old = creature(10, 100)
	const original = { ...newWaypoint(1, 2, 3), waitMs: 200, scriptId: 7, sourcePoint: 9 }
	old.waypoints = [original]
	layer.set([old, creature(20, 200)])
	spawnChange(layer, 'monster/10', { entry: 101 }, 'Change creature')
	spawnChange(layer, 'monster/20', { x: 4 }, 'Move')

	const batches: vmangos.SpawnEdit[][] = []
	let reads = 0
	const App = {
		ApplySpawnEdits: async (_map: string, _x: number, _y: number, _size: number, edits: vmangos.SpawnEdit[]) => {
			batches.push(edits)
			if (batches.length === 1) return { spawnRefused: 'spawn edit 1: object belongs to a pool' }
			if (edits.some((e) => e.created)) return { live: true, added: 1, changed: 0, deleted: 0, patrolError: 'guid read failed' }
			const result = { live: true, added: 0, changed: 1, deleted: 0 }
			return batches.length === 2 ? { ...result, patrolError: 'bad facing', patrolGuids: [30], skipped: ['event links, formation, addon values'] } : result
		},
		LoadSpawns: async () => {
			reads++
			if (reads === 3) throw new Error('offline')
			const rows = [creature(30, 101), creature(20, 200)]
			if (reads > 3) rows.push(creature(50, 200))
			return rows
		},
	}
	const { doc, engine, restore } = fixture(layer, App)
	try {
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
		assert.equal(spawnChange(layer, 'monster/20', { x: 7 }, 'Move'), null)
		assert.equal(doc.history.undo(), null)
		assert.equal(layer.get('monster/20')?.x, 4)
		await saveSpawns(engine)
		assert.equal(reads, 4)
		assert.equal(batches.length, 4)
		assert.equal(layer.get('monster/20')?.x, 4)
		await saveSpawns(engine)
		assert.equal(batches[4].length, 1)
		assert.equal(batches[4][0].created, false)
		assert.equal(batches[4][0].spawn.guid, 50)
		assert.deepEqual(batches[4][0].spawn.waypoints, [original])
		assert.equal(layer.editCount(), 1)
	} finally {
		restore()
	}
})

test('inserting, moving and deleting patrol points keep arrival actions with each point', () => {
	const a = { ...newWaypoint(1, 2, 3), waitMs: 10, sourcePoint: 8, orientation: 1.5, wanderDistance: 3, scriptId: 7 }
	const b = { ...a, sourcePoint: 12, waitMs: 20 }
	const inserted = withPoint([a, b], 1, newWaypoint(4, 5, 6), true)
	const moved = withPoint(inserted, 2, { ...inserted[2], x: 10 })
	assert.deepEqual(withPoint(moved, 0, null), [newWaypoint(4, 5, 6), { ...b, x: 10 }])
})

test('a Realm save and reload block spawn edits and history navigation, then release unrelated steps', async () => {
	const layer = new SpawnLayer()
	layer.set([creature(1, 100)])
	let finish!: () => void
	const wait = new Promise<void>((resolve) => {
		finish = resolve
	})
	const { doc, engine, restore } = fixture(layer, {
		ApplySpawnEdits: async () => {
			await wait
			return { live: true, changed: 1 }
		},
		LoadSpawns: async () => {
			assert.equal(layer.canEdit(), false)
			return [{ ...creature(1, 100), x: 5 }]
		},
	})
	try {
		let terrain = 2
		const step = {
			label: 'Terrain',
			undo: () => {
				terrain--
			},
			redo: () => {
				terrain++
			},
		}
		doc.history.push(step)
		doc.history.push(spawnChange(layer, 'monster/1', { x: 5 }, 'Move')!)
		doc.history.push(step)
		doc.history.undo()
		const saving = saveSpawns(engine)
		assert.equal(spawnChange(layer, 'monster/1', { x: 6 }, 'Move'), null)
		assert.equal(spawnDelete(layer, 'monster/1', 'Delete'), null)
		layer.add(creature(2, 100))
		assert.equal(doc.history.undo(), null)
		assert.equal(doc.history.redo(), null)
		assert.equal(doc.history.goTo(0), false)
		assert.match(ui.status, /Saving to the Realm/)
		assert.equal(layer.get('monster/1')?.x, 5)
		assert.equal(layer.spawns.length, 1)
		finish()
		await saving
		assert.equal(layer.editCount(), 0)
		assert.equal(layer.canEdit(), true)
		doc.history.redo()
		assert.equal(terrain, 2)
		doc.history.undo()
		doc.history.undo()
		assert.equal(terrain, 0)
		assert.equal(layer.get('monster/1')?.x, 5)
	} finally {
		restore()
	}
})

for (const action of ['delete', 'add', 'lost reply'] as const) {
	test('undo, redo and another save do not replay a Realm write after ' + action, async () => {
		const layer = new SpawnLayer()
		const deleting = action === 'delete'
		layer.set(deleting ? [creature(7, 100)] : [creature(6, 200)])
		let writes = 0
		const { doc, engine, restore } = fixture(layer, {
			ApplySpawnEdits: async () => {
				writes++
				if (action === 'lost reply') throw new Error('timeout')
				return { live: true, added: deleting ? 0 : 1, deleted: deleting ? 1 : 0, changed: 0 }
			},
			LoadSpawns: async () => (deleting ? [] : [creature(6, 200), creature(7, 100)]),
		})
		try {
			if (deleting) doc.history.push(spawnDelete(layer, 'monster/7', 'Delete')!)
			else {
				const left = creature(2 ** 48, 300)
				doc.history.push(spawnAdd(layer, left, 'Leave out'))
				doc.leftOut.add('spawn:monster/' + left.guid)
				doc.history.push(spawnAdd(layer, creature(left.guid + 1, 100), 'Place'))
			}
			await saveSpawns(engine)
			if (action === 'lost reply') assert.match(ui.status, /No confirmation.*timeout.*entry 100/)
			assert.equal(doc.history.undo(), null)
			assert.equal(doc.history.redo(), null)
			assert.equal(layer.editCount(), deleting ? 0 : 1)
			if (!deleting) {
				assert.equal(layer.get('monster/7')?.entry, 100)
				assert.equal(layer.get('monster/' + 2 ** 48)?.entry, 300)
			}
			await saveSpawns(engine)
			assert.equal(writes, 1)
		} finally {
			restore()
		}
	})
}

test('a failed read after a lost reply permits only a reload, scoped to this tab and Realm', async () => {
	const layer = new SpawnLayer()
	let writes = 0,
		reads = 0
	const { doc, engine, restore } = fixture(layer, {
		ApplySpawnEdits: async () => {
			writes++
			throw new Error('timeout')
		},
		LoadSpawns: async () => {
			reads++
			throw new Error('offline')
		},
	})
	try {
		doc.history.push(spawnAdd(layer, creature(2 ** 48, 100), 'Place'))
		await saveSpawns(engine)
		assert.equal(layer.canEdit(), false)
		assert.equal(doc.history.undo(), null)
		await saveSpawns(engine)
		assert.equal(writes, 1)
		assert.equal(reads, 2)
		layer.set([])
		assert.equal(layer.realmSave, null)
		layer.add(creature(2 ** 48 + 1, 101))
		await saveSpawns(engine)
		assert.equal(writes, 2)
		layer.dispose()
		assert.equal(layer.realmSave, null)
	} finally {
		restore()
	}
})

test('without a Realm, saving keeps the database guid and the undo step', async () => {
	const layer = new SpawnLayer()
	const { doc, engine, restore } = fixture(layer, { ApplySpawnEdits: async () => ({ added: 1, changed: 0, deleted: 0 }) })
	try {
		ui.realm = false
		doc.history.push(spawnAdd(layer, creature(7, 100), 'Place'))
		await saveSpawns(engine)
		assert.equal(layer.get('monster/7')?.entry, 100)
		assert.equal(layer.editCount(), 0)
		doc.history.undo()
		assert.equal(layer.spawns.length, 0)
	} finally {
		restore()
	}
})

test('after a lost reply a cyclic copy keeps its path pending on the new waypoint creature', async () => {
	const layer = new SpawnLayer()
	const path = [{ ...newWaypoint(1, 2, 3), waitMs: 4500 }]
	const { engine, restore } = fixture(layer, {
		ApplySpawnEdits: async () => {
			throw new Error('timeout')
		},
		LoadSpawns: async () => [{ ...creature(17, 100), movementType: 2 }],
	})
	try {
		layer.add({ ...creature(2 ** 48, 100), movementType: 3, waypoints: path })
		await saveSpawns(engine)
		assert.match(ui.status, /Patrols are still pending/)
		const edits = layer.edits()
		assert.equal(edits.length, 1)
		assert.equal(edits[0].created, false)
		assert.equal(edits[0].spawn.guid, 17)
		assert.equal(edits[0].spawn.movementType, 2)
		assert.deepEqual(edits[0].spawn.waypoints, path)
	} finally {
		restore()
	}
})

test('an unreachable Realm keeps the creature edit for the next save without reloading', async () => {
	const layer = new SpawnLayer()
	layer.set([creature(7, 100)])
	const batches: vmangos.SpawnEdit[][] = []
	let reads = 0
	const { doc, engine, restore } = fixture(layer, {
		ApplySpawnEdits: async (_map: string, _x: number, _y: number, _size: number, edits: vmangos.SpawnEdit[]) => {
			batches.push(edits)
			if (batches.length === 1) return { spawnRefused: 'The Realm is not reachable.' }
			return { live: true, added: 0, changed: 1, deleted: 0 }
		},
		LoadSpawns: async () => {
			reads++
			return [{ ...creature(7, 100), x: 8 }]
		},
	})
	try {
		doc.history.push(spawnChange(layer, 'monster/7', { x: 8 }, 'Move')!)
		await saveSpawns(engine)
		assert.match(ui.status, /Realm is not reachable/)
		assert.equal(reads, 0)
		assert.equal(layer.canEdit(), true)
		assert.equal(layer.editCount(), 1)
		assert.equal(doc.history.position, 1)
		await saveSpawns(engine)
		assert.equal(reads, 1)
		assert.equal(batches.length, 2)
		assert.equal(batches[1][0].spawn.x, 8)
		assert.equal(layer.editCount(), 0)
	} finally {
		restore()
	}
})
