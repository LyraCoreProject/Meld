<script lang="ts">
	import { ReadLootConditions, SaveLootConditions } from '../lib/wails/App'
	import type { vmangos } from '../lib/wails/models'
	import { RowList } from '../lib/ui/rowList.svelte'
	import { setStatus } from '../lib/state/editor.svelte'

	let { entry, skin, dirty = $bindable(false) }: { entry: number; skin: number; dirty?: boolean } = $props()
	let kind = $state('Death')
	const key = $derived(kind === 'Skinning' ? skin : entry)
	const rows = new RowList<vmangos.LootCondition[]>({
		empty: [],
		read: async () => (key ? ((await ReadLootConditions(kind, key)) ?? []) : []),
	})
	$effect(() => {
		const target = `${entry}/${kind}/${key}`
		if (rows.followed === target) return
		rows.followed = target
		rows.set([])
		void rows.load()
	})
	$effect(() => {
		dirty = rows.dirty
	})
	const equal = $derived(rows.rows.some((row) => row.equal))
	export function revert() {
		void rows.revert()
	}
	function save() {
		void rows.save('Saving loot conditions', async (items) => {
			const result = await SaveLootConditions(kind, key, items)
			if (result.refused) throw new Error(result.refused.message)
			if (!(await rows.load())) throw new Error('Loot saved. Reload before editing again.')
			setStatus('Saved loot conditions. Live now.', 5000)
		})
	}
</script>

<div class="head">
	<select aria-label="Loot list" bind:value={kind} disabled={dirty || rows.saving}>
		<option>Death</option><option>Pickpocket</option><option>Skinning</option>
	</select>
	<button disabled={rows.saving || rows.loading} onclick={revert}>{dirty ? 'Revert' : 'Reload'}</button>
	<button class="active" disabled={!dirty || rows.saving || rows.loading || equal} onclick={save}>Save conditions</button>
</div>
{#if kind === 'Skinning' && skin}<p>List {skin} is shared. Changes affect all creatures using it.</p>{/if}
{#if rows.error}<p class="error">{rows.error}</p>{/if}
{#if rows.loading}<p>Loading loot…</p>
{:else if !key}<p>This creature has no saved skinning list.</p>
{:else if !rows.rows.length}<p>No drops in this list.</p>
{:else}
	{#if equal}<p>This list is read-only because saving would reset equal chances.</p>
	{:else}<p>Enter a condition ID or 0 to clear it. Save or revert before switching lists.</p>{/if}
	<table>
		<thead><tr><th>Item</th><th>Group</th><th>Chance</th><th>Condition ID</th></tr></thead>
		<tbody>
			{#each rows.rows as row (row.id)}
				<tr
					><td>{row.item}{row.quest ? ' (quest)' : ''}</td><td>{row.group}</td><td>{row.equal ? 'Equal' : row.chance / 100 + '%'}</td>
					<td
						><input
							type="number"
							disabled={equal || rows.saving}
							min="0"
							max="4294967295"
							value={row.condition}
							oninput={(e) => (row.condition = Math.max(0, Math.min(4294967295, Math.floor(Number(e.currentTarget.value)))))}
						/></td
					></tr
				>
			{/each}
		</tbody>
	</table>
{/if}

<style>
	.head {
		display: flex;
		gap: 8px;
	}
	table {
		width: 100%;
		text-align: left;
	}
	td,
	th {
		padding: 4px;
		border-bottom: 1px solid var(--border);
	}
	input {
		width: 12ch;
	}
	.error {
		color: var(--danger-text);
	}
</style>
