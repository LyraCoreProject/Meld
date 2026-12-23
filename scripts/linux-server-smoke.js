// Runs in the built editor through frontend/probes/run.mjs.
for (let attempt = 0; attempt < 100; attempt++) {
	if (window.go?.main?.App && document.querySelector('.viewport canvas')?.clientWidth > 0) break
	await new Promise((resolve) => setTimeout(resolve, 100))
}
const canvas = document.querySelector('.viewport canvas')
if (!canvas?.clientWidth || !window.go?.main?.App) throw new Error('Editor viewport or Wails bindings did not load')
const rendererError = document.querySelector('.viewport .error')
if (rendererError) throw new Error(rendererError.textContent)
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
return { ok: true, realm: 'connection refused' }
