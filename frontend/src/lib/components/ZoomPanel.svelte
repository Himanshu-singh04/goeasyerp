<script lang="ts">
	// Zoom (Ctrl+F8, classic Zoom): every field of the record the cursor is on, in a side panel on
	// the right — field number, caption, database name and value, also the fields the page does not
	// show. It follows the cursor (stores/zoom.svelte.ts: the page the focus is in) and reads the
	// record itself (GET /api/tables/:table/zoom/:key), only while it is open.
	import { onMount } from 'svelte';
	import { zoom, ZOOM_KEY, type ZoomTarget } from '#lib/stores/zoom.svelte.js';
	import { api, type ZoomData, type ZoomField } from '#lib/services/api.js';
	import { t, ZOOM, BTN } from '#lib/services/i18n.svelte.js';
	import { currentLanguage } from '#lib/stores/session.js';
	import { currentUser } from '#lib/stores/user.js';
	import { getShortcutKey } from '#lib/utils/shortcuts.js';
	import { formatShortcut } from '#lib/utils/shortcutDisplay.svelte.js';
	import { formatDate, formatDateTime, formatDecimal, isDateType, isDateTimeType, isDecimalType, isNumberType } from '#lib/utils/fieldHelpers.js';
	import { copyText } from '#lib/utils/clipboard.js';
	import { toast } from '#lib/stores/toast.js';

	let locale = $state('en-US');
	currentLanguage.subscribe((lang) => (locale = lang));

	let data = $state<ZoomData | null>(null);
	let loading = $state(false);
	let error = $state('');
	let search = $state('');
	let selected = $state<string | null>(null);
	let panel = $state<HTMLElement | null>(null);
	let searchInput = $state<HTMLInputElement | null>(null);
	// where the focus was before it came into the panel: Esc goes back there
	let returnFocus: HTMLElement | null = null;

	const target = $derived<ZoomTarget | null>(zoom.open ? (zoom.active?.target() ?? null) : null);
	// the request's identity: a new one only when the record, its FlowFilters or its version change
	const requestKey = $derived(target ? JSON.stringify([target.table, target.key, target.flowFilters ?? [], target.version ?? null]) : '');

	let requestNo = 0;
	$effect(() => {
		const key = requestKey;
		const current = target;
		if (!key || !current) {
			data = null;
			error = '';
			return;
		}
		const no = ++requestNo;
		// a short pause: moving through a list with the arrow keys reads only where it stops
		const timer = setTimeout(async () => {
			loading = true;
			try {
				const result = await api.getZoom(current.table, current.key, current.flowFilters);
				if (no !== requestNo) return;
				data = result;
				error = '';
			} catch (e) {
				if (no !== requestNo) return;
				data = null;
				error = e instanceof Error ? e.message : String(e);
			} finally {
				if (no === requestNo) loading = false;
			}
		}, 120);
		return () => clearTimeout(timer);
	});

	function valueText(f: ZoomField): string {
		const v = f.value;
		if (v === null || v === undefined || v === '') return '';
		if (f.class === 'flow_filter') return String(v);
		const options = data?.options?.[f.name];
		if (options) return options[String(v)] ?? String(v);
		if (typeof v === 'boolean' || f.type === 'Boolean') return v === true || v === 'true' ? t(BTN.YES) : t(BTN.NO);
		if (isDateType(f.type)) return formatDate(String(v), locale);
		if (isDateTimeType(f.type)) return formatDateTime(String(v), locale);
		if (isDecimalType(f.type)) return formatDecimal(v, f.decimal_places || '0:5');
		return String(v);
	}

	const rows = $derived.by(() => {
		const fields = data?.fields ?? [];
		const q = search.trim().toLowerCase();
		return fields
			.map((f) => ({ field: f, text: valueText(f) }))
			.filter(({ field, text }) =>
				!q ||
				String(field.no).includes(q) ||
				field.caption.toLowerCase().includes(q) ||
				field.name.toLowerCase().includes(q) ||
				text.toLowerCase().includes(q)
			);
	});

	// ---- Keyboard: Ctrl+F8 opens/closes from anywhere; inside, arrows, Ctrl+C, Esc ----
	onMount(() => {
		void zoom.load($currentUser?.user_id);
		function onKey(event: KeyboardEvent) {
			if (getShortcutKey(event) !== ZOOM_KEY) return;
			event.preventDefault();
			event.stopPropagation();
			if (zoom.open && panel?.contains(document.activeElement)) {
				zoom.setOpen(false);
				goBack();
				return;
			}
			zoom.toggle();
		}
		function onFocusIn(event: FocusEvent) {
			if (panel && event.target instanceof Node && panel.contains(event.target)) return;
			zoom.focusMoved(event.target);
			if (event.target instanceof HTMLElement) returnFocus = event.target;
		}
		window.addEventListener('keydown', onKey, true);
		window.addEventListener('focusin', onFocusIn, true);
		return () => {
			window.removeEventListener('keydown', onKey, true);
			window.removeEventListener('focusin', onFocusIn, true);
		};
	});

	// the panel's width moves the page and modal dialogs aside (app.css: --zoom-offset)
	$effect(() => {
		const root = document.documentElement;
		if (zoom.open) {
			root.style.setProperty('--zoom-offset', `${zoom.width}px`);
			root.classList.add('zoom-open');
		} else {
			root.style.removeProperty('--zoom-offset');
			root.classList.remove('zoom-open');
		}
	});

	function goBack() {
		if (returnFocus?.isConnected) returnFocus.focus({ preventScroll: true });
	}

	function moveSelection(step: number) {
		if (rows.length === 0) return;
		const index = rows.findIndex((r) => r.field.name === selected);
		const next = Math.min(rows.length - 1, Math.max(0, index < 0 ? 0 : index + step));
		selected = rows[next].field.name;
		panel?.querySelector<HTMLElement>(`[data-zoom-row="${CSS.escape(selected)}"]`)?.scrollIntoView({ block: 'nearest' });
	}

	async function copy(text: string) {
		if (await copyText(text)) toast.success(t(ZOOM.COPIED));
	}

	function allText(): string {
		const head = [t(ZOOM.FIELD_NO), t(ZOOM.CAPTION), t(ZOOM.DB_NAME), t(ZOOM.VALUE)].join('\t');
		return [head, ...rows.map(({ field, text }) => [field.no, field.caption, field.name, text].join('\t'))].join('\n');
	}

	function handleKeydown(event: KeyboardEvent) {
		const inSearch = event.target === searchInput;
		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			if (inSearch && search) search = '';
			else goBack();
			return;
		}
		if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
			event.preventDefault();
			moveSelection(event.key === 'ArrowDown' ? 1 : -1);
			if (inSearch) panel?.querySelector<HTMLElement>('.zoom-rows')?.focus();
			return;
		}
		// Ctrl+C on a row (not in the search box, not with text selected): the row's value
		if (!inSearch && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'c' && !window.getSelection()?.toString()) {
			const row = rows.find((r) => r.field.name === selected);
			if (row) {
				event.preventDefault();
				void copy(row.text);
			}
		}
	}

	// ---- Resizing: drag the left edge ----
	function startResize(event: PointerEvent) {
		event.preventDefault();
		const startX = event.clientX;
		const startWidth = zoom.width;
		const move = (e: PointerEvent) => zoom.setWidth(startWidth + (startX - e.clientX));
		const up = () => {
			window.removeEventListener('pointermove', move);
			window.removeEventListener('pointerup', up);
		};
		window.addEventListener('pointermove', move);
		window.addEventListener('pointerup', up);
	}
</script>

{#if zoom.open}
	<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
	<aside
		class="zoom-panel"
		style:width={`${zoom.width}px`}
		bind:this={panel}
		data-zoom-panel
		aria-label={t(ZOOM.TITLE)}
		onkeydown={handleKeydown}
	>
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="zoom-resize" onpointerdown={startResize} title={t(ZOOM.RESIZE)}></div>
		<header class="zoom-header">
			<div class="zoom-title">
				<span class="font-semibold">{t(ZOOM.TITLE)}</span>
				{#if data}<span class="zoom-table">{data.table}</span>{/if}
			</div>
			<button type="button" class="zoom-icon-btn" onclick={() => void copy(allText())} disabled={!data} title={t(ZOOM.COPY_ALL)} aria-label={t(ZOOM.COPY_ALL)}>
				<svg xmlns="http://www.w3.org/2000/svg" class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><rect x="9" y="9" width="11" height="11" rx="2" /><path d="M5 15V5a2 2 0 0 1 2-2h10" /></svg>
			</button>
			<button type="button" class="zoom-icon-btn" onclick={() => { zoom.setOpen(false); goBack(); }} title={`${t(ZOOM.CLOSE)} (${formatShortcut(ZOOM_KEY)})`} aria-label={t(ZOOM.CLOSE)}>
				<svg xmlns="http://www.w3.org/2000/svg" class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" /></svg>
			</button>
		</header>
		<div class="zoom-search">
			<input
				bind:this={searchInput}
				bind:value={search}
				type="search"
				autocomplete="off"
				placeholder={t(ZOOM.SEARCH)}
				aria-label={t(ZOOM.SEARCH)}
			/>
		</div>
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div class="zoom-rows" tabindex="0" role="grid" aria-busy={loading}>
			{#if !target}
				<p class="zoom-note">{t(ZOOM.NO_RECORD)}</p>
			{:else if error}
				<p class="zoom-note zoom-error">{error}</p>
			{:else if data}
				<table>
					<thead>
						<tr>
							<th class="numeric">{t(ZOOM.FIELD_NO)}</th>
							<th>{t(ZOOM.CAPTION)}</th>
							<th>{t(ZOOM.DB_NAME)}</th>
							<th>{t(ZOOM.VALUE)}</th>
						</tr>
					</thead>
					<tbody>
						{#each rows as { field, text } (field.name)}
							<tr
								data-zoom-row={field.name}
								class:selected={selected === field.name}
								class:flow={field.class === 'flow_field'}
								class:filter={field.class === 'flow_filter'}
								onclick={() => (selected = field.name)}
							>
								<td class="numeric">{field.no}</td>
								<td class:font-semibold={field.primary_key} title={field.caption}>{field.caption}</td>
								<td class="zoom-name" title={field.name}>{field.name}</td>
								<td class:numeric={isNumberType(field.type) && !data.options?.[field.name]} class:amount={isDecimalType(field.type)} title={text}>{text}</td>
							</tr>
						{/each}
					</tbody>
				</table>
				{#if rows.length === 0}
					<p class="zoom-note">{t(ZOOM.NO_MATCH)}</p>
				{/if}
			{:else if loading}
				<p class="zoom-note">…</p>
			{/if}
		</div>
		<footer class="zoom-footer">{t(ZOOM.LEGEND)}</footer>
	</aside>
{/if}

<style>
	@reference '../../app.css';
	.zoom-panel {
		position: fixed;
		top: 0;
		right: 0;
		bottom: 0;
		z-index: 60; /* above modal dialogs (50), below menus (1000) and messages (1100) */
		display: flex;
		flex-direction: column;
		background-color: rgb(var(--surface));
		color: rgb(var(--fg));
		border-left: 1px solid rgb(var(--gray-300));
		box-shadow: -4px 0 12px rgb(0 0 0 / 0.08);
		font-size: 0.8125rem;
	}
	:global(.dark) .zoom-panel {
		background-color: rgb(var(--gray-800));
		border-left-color: rgb(var(--gray-700));
	}
	.zoom-resize {
		position: absolute;
		left: -3px;
		top: 0;
		bottom: 0;
		width: 6px;
		cursor: col-resize;
	}
	.zoom-header {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.5rem 0.5rem 0.5rem 0.75rem;
		border-bottom: 1px solid rgb(var(--gray-200));
	}
	.zoom-title {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.zoom-table {
		color: rgb(var(--gray-500));
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.zoom-icon-btn {
		padding: 0.375rem;
		border-radius: 0.25rem;
		color: rgb(var(--gray-600));
	}
	:global(.dark) .zoom-icon-btn {
		color: rgb(var(--gray-300));
	}
	.zoom-icon-btn:hover:not(:disabled) {
		background-color: rgb(var(--gray-100));
	}
	:global(.dark) .zoom-icon-btn:hover:not(:disabled) {
		background-color: rgb(var(--gray-700));
	}
	.zoom-icon-btn:disabled {
		opacity: 0.4;
	}
	.zoom-search {
		padding: 0.5rem 0.75rem;
	}
	.zoom-search input {
		width: 100%;
		padding: 0.25rem 0.5rem;
		border: 1px solid rgb(var(--gray-300));
		border-radius: 0.25rem;
		background-color: rgb(var(--surface));
		color: inherit;
	}
	:global(.dark) .zoom-search input {
		background-color: rgb(var(--gray-900));
		border-color: rgb(var(--gray-600));
	}
	.zoom-rows {
		flex: 1;
		overflow: auto;
		outline: none;
	}
	.zoom-rows:focus-visible tr.selected td {
		outline: 1px solid rgb(var(--accent-500));
		outline-offset: -1px;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		table-layout: fixed;
	}
	th {
		position: sticky;
		top: 0;
		background-color: rgb(var(--gray-50));
		text-align: left;
		font-weight: 600;
		padding: 0.25rem 0.5rem;
		border-bottom: 1px solid rgb(var(--gray-200));
	}
	:global(.dark) th {
		background-color: rgb(var(--gray-900));
		border-bottom-color: rgb(var(--gray-700));
	}
	th:nth-child(1) {
		width: 4rem;
	}
	th:nth-child(3) {
		width: 30%;
	}
	td {
		padding: 0.1875rem 0.5rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		border-bottom: 1px solid rgb(var(--gray-100));
	}
	:global(.dark) td {
		border-bottom-color: rgb(var(--gray-700));
	}
	.numeric {
		text-align: right;
	}
	.zoom-name {
		color: rgb(var(--gray-500));
		font-family: var(--font-mono);
		font-size: 0.75rem;
	}
	tr.selected td {
		background-color: rgb(var(--row-selected));
	}
	tr.flow td:last-child {
		font-style: italic;
	}
	tr.filter td:last-child {
		color: rgb(var(--accent-600));
	}
	.zoom-note {
		padding: 1rem 0.75rem;
		color: rgb(var(--gray-500));
	}
	.zoom-error {
		color: rgb(var(--danger-600));
	}
	.zoom-footer {
		padding: 0.375rem 0.75rem;
		border-top: 1px solid rgb(var(--gray-200));
		color: rgb(var(--gray-500));
		font-size: 0.75rem;
	}
</style>
