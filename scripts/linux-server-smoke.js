// Runs in the built editor through frontend/probes/run.mjs.
const app = window.go.main.App
const realm = await app.LyraCore()
if (!realm.session || !realm.hasToken || realm.url !== 'http://127.0.0.1:1' || realm.database !== 'lyracore') {
	throw new Error('Expected the unreachable LyraCore session')
}
let refusal
try {
	await app.ReadCreature(1)
} catch (error) {
	refusal = String(error)
}
if (!refusal?.includes('connection refused')) {
	throw new Error(`Expected the Realm connection to be refused, got ${refusal}`)
}
await P.frames(1)
return { ok: true, realm: 'connection refused' }
