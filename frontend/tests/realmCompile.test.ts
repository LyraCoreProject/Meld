import './runes.ts'
import { test } from 'bun:test'
import assert from 'node:assert/strict'
import type { Engine } from '../src/lib/engine/Engine'

const { SpawnLayer } = await import('../src/lib/world/SpawnLayer.ts')
const { compileRegion } = await import('../src/lib/io/compile.ts')
const { editor, prefs, ui } = await import('../src/lib/state/editor.svelte.ts')
const { setRealmSaves } = await import('../src/lib/state/saving.ts')

test('Realm compile saves spawn-only edits, warns after terrain writes and never asks for a server', async () => {
	const g = globalThis as Record<string, unknown>
	const before = { go: g.go, realm: ui.realm, block: editor.regionBlock, map: editor.regionMap, check: prefs.checkBeforeCompile }
	const calls: string[] = []
	let patch = ''
	const doc = { history: { changes: 1, forgetSpawns: () => {} }, spawnLayer: new SpawnLayer(), leftOut: new Set<string>() }
	const region = { mapName: 'Azeroth', x: 30, y: 30, size: 1 }
	const engine = {
		activeDocumentId: () => 1,
		activeDocument: () => doc,
		activeRegion: () => region,
		regionKey: () => 'key',
		otherEditedRegions: () => [],
		regionLiquids: () => ({ liquids: [] }),
		regionObjects: () => [],
		outerHeights: () => new Float32Array(),
		exportInput: () => ({ size: 0, cellSize: 1, objects: [] }),
		spawnEdits: () => [{ spawn: { kind: 'object', guid: 1 } }],
		setSpawns: () => calls.push('saved'),
	} as unknown as Engine
	g.go = {
		main: {
			App: {
				SaveRegion: async () => {
					calls.push('client')
					return { patch, tiles: 1, changed: patch ? 1 : 0, mapId: 0, changedTiles: ['30_30'] }
				},
				LoadSpawns: async () => [],
				ApplySpawnEdits: async () => {
					calls.push('realm')
					return { live: true, changed: 1, added: 0, deleted: 0 }
				},
				VmangosPath: async () => {
					calls.push('server')
					return 'unused'
				},
			},
		},
	}
	try {
		setRealmSaves(true)
		editor.regionBlock = region
		editor.regionMap = region.mapName
		prefs.checkBeforeCompile = false
		await compileRegion(engine, 'all')
		assert.deepEqual(calls, ['client', 'realm', 'saved'])
		assert.match(ui.status, /saved spawns to the realm/i)
		assert.doesNotMatch(ui.status, /restart|vmangos/i)

		patch = 'patch-4.MPQ'
		for (const target of ['client', 'all', 'server'] as const) {
			calls.length = 0
			await compileRegion(engine, target)
			assert.deepEqual(calls, target === 'client' ? ['client'] : target === 'all' ? ['client', 'realm', 'saved'] : [])
			assert.match(ui.status, /old ground, water and collision/)
			assert.doesNotMatch(ui.status, /restart|vmangos/i)
		}
	} finally {
		doc.spawnLayer.dispose()
		setRealmSaves(before.realm)
		editor.regionBlock = before.block
		editor.regionMap = before.map
		prefs.checkBeforeCompile = before.check
		if (before.go === undefined) delete g.go
		else g.go = before.go
	}
})
