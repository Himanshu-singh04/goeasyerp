<script lang="ts">
	// Edit Favorites (main menu → Favorites): the user's favorites in their order — move, remove —
	// and a search over the menu to add entries. Every change is saved at once.
	import { tick } from 'svelte';
	import Modal from '#lib/components/Modal.svelte';
	import { t, HOME, BTN } from '#lib/services/i18n.svelte.js';
	import { favorites, setFavorites } from '#lib/stores/favorites.svelte.js';
	import { favoriteEntries, favoriteRef, moveFavorite, toggleFavorite } from '#lib/utils/favorites.js';
	import { searchMenu } from '#lib/utils/mainMenu.js';
	import { formatShortcut } from '#lib/utils/shortcutDisplay.svelte.js';
	import type { MenuGroup } from '#lib/types/pages.js';

	interface Props {
		modules: MenuGroup[];
		onclose: () => void;
	}
	let { modules, onclose }: Props = $props();

	let query = $state('');
	let selected = $state<string | null>(null);
	let listEl: HTMLElement | null = $state(null);
	let searchEl: HTMLInputElement | null = $state(null);

	const entries = $derived(favoriteEntries(modules, favorites.refs));
	const refs = $derived(entries.map((e) => e.ref));
	const index = $derived(selected ? refs.indexOf(selected) : -1);

	// entries to add: available, not a favorite yet, each once
	const results = $derived.by(() => {
		const seen = new Set(favorites.refs);
		return searchMenu(modules, query)
			.flatMap((r) => {
				const ref = favoriteRef(r.item);
				if (!ref || !r.item.enabled || seen.has(ref)) return [];
				seen.add(ref);
				return [{ ref, name: r.item.name, path: r.path.slice(0, -1).join(' › ') }];
			})
			.slice(0, 50);
	});

	function add(ref: string) {
		void setFavorites(toggleFavorite(favorites.refs, ref));
		selected = ref;
		query = '';
		searchEl?.focus();
		void showSelected();
	}

	function select(i: number) {
		selected = refs[Math.max(0, Math.min(i, refs.length - 1))] ?? null;
		void showSelected();
	}

	async function showSelected() {
		await tick();
		listEl?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
	}

	function move(step: -1 | 1) {
		if (!selected) return;
		void setFavorites(moveFavorite(favorites.refs, refs, selected, step));
		void showSelected();
	}

	function remove() {
		if (!selected || index < 0) return;
		const next = refs[index + 1] ?? refs[index - 1] ?? null;
		void setFavorites(favorites.refs.filter((r) => r !== selected));
		selected = next;
		listEl?.focus();
	}

	function handleListKeydown(event: KeyboardEvent) {
		if (event.ctrlKey || event.metaKey || event.shiftKey) return;
		const step = event.key === 'ArrowUp' ? -1 : event.key === 'ArrowDown' ? 1 : 0;
		if (step && event.altKey) move(step);
		else if (step) select(index < 0 ? 0 : index + step);
		else if (event.key === 'Home') select(0);
		else if (event.key === 'End') select(refs.length - 1);
		else if (event.key === 'Delete') remove();
		else return;
		event.preventDefault();
	}

	function focusResult(i: number) {
		const buttons = document.querySelectorAll<HTMLButtonElement>('[data-favorites] button[data-add]');
		if (i < 0) searchEl?.focus();
		else buttons[Math.min(i, buttons.length - 1)]?.focus();
	}

	function handleSearchKeydown(event: KeyboardEvent) {
		if (event.key === 'ArrowDown' && results.length) focusResult(0);
		else if (event.key === 'Enter') {
			if (results.length) add(results[0].ref);
		} else if (event.key === 'Escape' && query) query = '';
		else return;
		event.preventDefault();
	}

	function handleResultKeydown(event: KeyboardEvent, i: number) {
		if (event.key === 'ArrowDown') focusResult(i + 1);
		else if (event.key === 'ArrowUp') focusResult(i - 1);
		else return;
		event.preventDefault();
	}
</script>

<Modal open={true} {onclose} title={t(HOME.FAVORITES_EDIT)}>
	<div class="favorites" data-favorites>
		<h2 id="modal-title" class="dialog-title">{t(HOME.FAVORITES_EDIT)}</h2>

		<input
			bind:this={searchEl}
			bind:value={query}
			type="search"
			autocomplete="off"
			placeholder={t(HOME.FAVORITES_SEARCH)}
			aria-label={t(HOME.FAVORITES_SEARCH)}
			onkeydown={handleSearchKeydown}
		/>
		{#if query.trim()}
			<div class="results">
				{#each results as r, i (r.ref)}
					<button type="button" data-add class="result" onclick={() => add(r.ref)} onkeydown={(e) => handleResultKeydown(e, i)}>
						<span class="plus">+</span>
						<span>{r.name}</span>
						<span class="path">{r.path}</span>
					</button>
				{:else}
					<p class="empty">{t(HOME.MENU_NO_RESULTS)}</p>
				{/each}
			</div>
		{/if}

		<div class="list-row">
			<div
				bind:this={listEl}
				class="list"
				role="listbox"
				tabindex="0"
				aria-label={t(HOME.FAVORITES)}
				aria-activedescendant={index >= 0 ? `favorite-${index}` : undefined}
				onkeydown={handleListKeydown}
				onfocus={() => index < 0 && select(0)}
			>
				{#each entries as e, i (e.ref)}
					<!-- svelte-ignore a11y_click_events_have_key_events -->
					<div id="favorite-{i}" role="option" tabindex="-1" aria-selected={e.ref === selected} class="option" onclick={() => (selected = e.ref)}>
						<span>{e.item.name}</span>
						<span class="path">{e.path.join(' › ')}</span>
					</div>
				{:else}
					<p class="empty">{t(HOME.FAVORITES_EMPTY, formatShortcut('Ctrl+D'))}</p>
				{/each}
			</div>
			<div class="buttons">
				<button type="button" class="btn btn-secondary" disabled={index <= 0} onclick={() => move(-1)}>{t(HOME.FAVORITES_UP, formatShortcut('Alt+↑'))}</button>
				<button type="button" class="btn btn-secondary" disabled={index < 0 || index === refs.length - 1} onclick={() => move(1)}>{t(HOME.FAVORITES_DOWN, formatShortcut('Alt+↓'))}</button>
				<button type="button" class="btn btn-secondary" disabled={index < 0} onclick={remove}>{t(HOME.FAVORITES_DELETE, formatShortcut('Delete'))}</button>
			</div>
		</div>

		<div class="footer">
			<button type="button" class="btn btn-primary" onclick={onclose}>{t(BTN.CLOSE)}</button>
		</div>
	</div>
</Modal>

<style>
	@reference '../../../app.css';
	.favorites {
		@apply p-6 flex flex-col gap-3;
	}
	.dialog-title {
		@apply text-xl font-bold text-heading;
	}
	input {
		@apply w-full py-1.5 px-2 bg-surface border border-gray-300 rounded-md text-fg;
	}
	.results {
		@apply flex flex-col overflow-y-auto rounded-md border border-gray-300;
		max-height: 12rem;
	}
	.result {
		@apply flex items-baseline gap-2 px-2 py-1 text-left text-fg hover:bg-gray-100;
	}
	.result:focus {
		@apply outline-hidden bg-blue-50;
	}
	.plus {
		@apply font-semibold text-gray-500;
	}
	.list-row {
		@apply flex gap-3;
	}
	.list {
		@apply flex-1 min-w-0 overflow-y-auto rounded-md border border-gray-300;
		height: 16rem;
	}
	.list:focus {
		@apply outline-hidden ring-2 ring-blue-400;
	}
	.option {
		@apply flex items-baseline gap-2 px-2 py-1 text-fg cursor-default;
	}
	.option[aria-selected='true'] {
		background: rgb(var(--row-selected));
	}
	.path {
		@apply text-xs text-gray-500;
	}
	.empty {
		@apply p-2 text-sm text-gray-500;
	}
	.buttons {
		@apply flex flex-col gap-2 whitespace-nowrap;
	}
	.footer {
		@apply flex justify-end;
	}
	:global(.dark) .path,
	:global(.dark) .empty {
		@apply text-gray-400;
	}
	:global(.dark) .dialog-title {
		@apply text-blue-400;
	}
	/* the surface colour is the light mode's */
	:global(.dark) input {
		@apply bg-gray-900;
	}
	:global(.dark) input,
	:global(.dark) .results,
	:global(.dark) .list {
		@apply border-gray-600;
	}
	:global(.dark) .result:hover {
		@apply bg-gray-700;
	}
	:global(.dark) .result:focus {
		@apply bg-blue-900;
	}
</style>
