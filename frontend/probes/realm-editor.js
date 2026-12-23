// Save an item and a creature through a disposable Realm's packaged editor, and check its menu refusals.
// tier: manual
// timeout: 300
// touches: frontend/src/components/ItemEditor.svelte, frontend/src/components/CreatureEditor.svelte, frontend/src/lib/ui/realm.ts, frontend/probes/run.mjs

const env = window.__probeEnv
const item = env.PROBE_REALM_ITEM
if (env.PROBE_REALM_DISPOSABLE !== '1' || !/^\d+$/.test(item ?? '')) {
	throw new Error('Requires the disposable Realm fixture and its item entry')
}
const creature = '5080102'
let step = ''
async function until(description, find) {
	window.__probeStep = step = description
	for (let i = 0; i < 100; i++) {
		const value = find()
		if (value) return value
		await new Promise((resolve) => setTimeout(resolve, 100))
	}
	const detail = document.querySelector('[role="dialog"] .error')?.textContent?.trim()
	throw new Error(detail ? `${step}: ${detail}` : `Timed out waiting for ${step}`)
}
const text = (node) => node.textContent.trim().replace(/\s+/g, ' ')
const button = (root, match, selector = 'button') => [...root.querySelectorAll(selector)].find((node) => match.test(text(node)))
const menuItem = (menu, label) => [...menu.querySelectorAll('button .label')].find((node) => text(node) === label)?.closest('button')
async function openMenu(name) {
	const title = await until(`${name} menu button`, () => button(document, new RegExp(`^${name}$`), '.menubar button[aria-haspopup="menu"]'))
	title.click()
	return until(`${name} menu`, () => document.querySelector(`[role="menu"][aria-label="${name}"]`))
}
function type(input, value) {
	input.focus()
	input.value = value
	input.dispatchEvent(new Event('input', { bubbles: true }))
	input.blur()
}
async function shot(name) {
	// Give Svelte and Chrome one paint before asking CDP for the whole viewport.
	await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
	await P.bun('screenshot', name)
}

try {
	const menus = {
		File: ['Compile to Server', 'Start Server', 'Stop Server'],
		Tools: ['Quests…', 'Game Objects…', 'Characters and Accounts…'],
		World: ['Zones…', 'Portals and Area Triggers…', 'Flight Paths…', 'Graveyards…'],
	}
	for (const [name, labels] of Object.entries(menus)) {
		const menu = await openMenu(name)
		await until(`Realm refusals in ${name}`, () =>
			labels.every((label) => {
				const action = menuItem(menu, label)
				return action?.disabled && /realm/i.test(action.title)
			}),
		)
		await shot(`menu-${name.toLowerCase()}`)
		document.querySelector('.menubar button[aria-expanded="true"]').click()
	}

	menuItem(await openMenu('Tools'), 'Items…').click()
	const items = await until('item editor', () => document.querySelector('[data-editor="item"]'))
	type(await until('item search', () => items.querySelector('[aria-label="Find an item"]')), item)
	const itemResult = await until(`seeded item ${item}`, () => items.querySelector(`ul.found [title="Item ${item}"]`)?.closest('button'))
	itemResult.click()
	const name = await until('original item name', () => {
		const field = items.querySelector('[data-col="name"] input')
		return field?.value === 'Edited item' && field
	})
	type(name, 'Realm browser probe item')
	;(await until('Save item', () => button(items, /^Save item \(/, 'header button:not(:disabled)'))).click()
	await until('live item save', () => /Realm browser probe item.*Live now\./.test(items.querySelector('.bar.ok')?.textContent ?? ''))
	await shot('item-saved')
	button(items, /^Close$/, 'header button').click()

	menuItem(await openMenu('Tools'), 'Creatures…').click()
	const creatures = await until('creature search', () => document.querySelector('[role="dialog"][aria-label="Creatures"]'))
	type(creatures.querySelector('input[type="search"]'), creature)
	;(await until(`seeded creature ${creature}`, () => button(creatures, /Scout.*5080102/, 'ul.found button'))).click()
	const editor = await until('creature editor', () => document.querySelector('[data-editor="creature"]'))
	for (const column of ['level_min', 'level_max']) {
		const level = await until(column, () => {
			const field = editor.querySelector(`[data-col="${column}"] input`)
			return field?.value === '10' && field
		})
		type(level, '11')
	}
	;(await until('Save creature', () => button(editor, /^Save creature \(/, 'header button:not(:disabled)'))).click()
	await until('live creature save', () => /Scout.*Live now\./.test(editor.querySelector('.bar.ok')?.textContent ?? ''))
	await shot('creature-saved')
	for (const tab of ['Spells', 'Looks']) {
		const pattern = new RegExp(`^${tab}$`)
		;(await until(`${tab} tab`, () => button(editor, pattern, 'nav.tabs button'))).click()
		await until(`${tab} tab selected`, () => button(editor, pattern, 'nav.tabs button.on'))
		if (tab === 'Spells') {
			await until('Realm spell controls', () => [...editor.querySelectorAll('.spells p')].some((p) => text(p).includes('first spell is the fallback cast')))
		} else {
			await until('Realm display controls', () => [...editor.querySelectorAll('p')].some((p) => text(p).includes('Scales are absolute')))
		}
		await shot(`creature-${tab.toLowerCase()}`)
	}
	return { ok: true, item: Number(item), creature: Number(creature) }
} catch (error) {
	await shot('failure').catch(() => {})
	throw error
}
