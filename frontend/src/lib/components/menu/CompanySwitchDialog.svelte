<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { t, MENU, LOGIN, PLC, BTN, ERR } from '#lib/services/i18n.svelte.js';
	import { api } from '#lib/services/api.js';
	import { companyLabel, filterCompanies, suggestCompanyName, type CompanyInfo } from '#lib/utils/company.js';

	// Switch Company dialog (Ctrl+O). Typing filters the list,
	// ArrowUp/Down move, Enter switches, Escape closes. Companies show their display
	// name; `current` and `onselect` use the technical name. A SUPER user also gets
	// New Company (Alt+N): the display name, and the technical name suggested from it.
	interface Props {
		companies: CompanyInfo[];
		current: string;
		switching?: boolean;
		onselect: (company: string) => void;
		onclose: () => void;
		/** a company was made (its technical name): the caller reloads the list and switches */
		oncreated?: (company: string) => void;
	}

	let { companies, current, switching = false, onselect, onclose, oncreated }: Props = $props();

	let canCreate = $state(false);
	let creating = $state(false); // the New Company form is shown
	let saving = $state(false);
	let createError = $state('');
	let newDisplayName = $state('');
	let newName = $state('');
	// the technical name follows the display name until the user types one of their own
	let nameTyped = $state(false);
	let displayNameElement: HTMLInputElement | null = $state(null);

	let filter = $state('');
	let highlighted = $state(0);
	let inputElement: HTMLInputElement | null = $state(null);
	let listElement: HTMLUListElement | null = $state(null);

	const filtered = $derived(filterCompanies(companies, filter));

	// Start on the current company
	onMount(() => {
		// the server says whether this user may make companies (SUPER)
		api.getCurrentUser()
			.then((r) => (canCreate = !!r.data?.can_create_company))
			.catch(() => {});
		highlighted = Math.max(0, companies.findIndex((c) => c.name === current));
		tick().then(() => {
			inputElement?.focus();
			scrollHighlightedIntoView();
		});
	});

	function handleInput() {
		highlighted = 0;
	}

	function scrollHighlightedIntoView() {
		const item = listElement?.children[highlighted] as HTMLElement | undefined;
		item?.scrollIntoView({ block: 'nearest' });
	}

	function move(delta: number) {
		if (filtered.length === 0) return;
		highlighted = Math.min(filtered.length - 1, Math.max(0, highlighted + delta));
		tick().then(scrollHighlightedIntoView);
	}

	function choose(company: CompanyInfo | undefined) {
		if (!company || switching) return;
		if (company.name === current) {
			onclose();
			return;
		}
		onselect(company.name);
	}

	function openCreate() {
		if (!canCreate) return;
		creating = true;
		createError = '';
		tick().then(() => displayNameElement?.focus());
	}

	function closeCreate() {
		creating = false;
		newDisplayName = '';
		newName = '';
		nameTyped = false;
		createError = '';
		tick().then(() => inputElement?.focus());
	}

	function handleDisplayNameInput() {
		if (!nameTyped) newName = suggestCompanyName(newDisplayName);
	}

	function handleNameInput() {
		// cleared again: it follows the display name once more
		nameTyped = newName.trim() !== '';
		if (!nameTyped) newName = suggestCompanyName(newDisplayName);
	}

	async function createCompany() {
		if (saving) return;
		createError = '';
		if (!newName.trim()) {
			createError = t(ERR.COMPANY_NAME_REQUIRED);
			return;
		}
		saving = true;
		try {
			const response = await api.createCompany(newName.trim(), newDisplayName.trim());
			if (response.success && response.data) {
				oncreated?.(response.data.name);
			} else {
				createError = response.error || t(ERR.FAILED_CREATE_COMPANY);
			}
		} catch (err: any) {
			createError = err?.message || t(ERR.FAILED_CREATE_COMPANY);
		} finally {
			saving = false;
		}
	}

	function handleCreateKeydown(event: KeyboardEvent) {
		if (event.key === 'Enter') {
			event.preventDefault();
			createCompany();
		} else if (event.key === 'Escape') {
			event.preventDefault();
			closeCreate();
		}
		// Tab moves between the form's fields and buttons
	}

	function handleKeydown(event: KeyboardEvent) {
		// Keys stay in the dialog: the page underneath must not act on them
		event.stopPropagation();
		if (creating) {
			handleCreateKeydown(event);
			return;
		}
		if (event.altKey && (event.key === 'n' || event.key === 'N')) {
			event.preventDefault();
			openCreate();
			return;
		}
		switch (event.key) {
			case 'ArrowDown':
				event.preventDefault();
				move(1);
				break;
			case 'ArrowUp':
				event.preventDefault();
				move(-1);
				break;
			case 'PageDown':
				event.preventDefault();
				move(10);
				break;
			case 'PageUp':
				event.preventDefault();
				move(-10);
				break;
			case 'Enter':
				event.preventDefault();
				choose(filtered[highlighted]);
				break;
			case 'Escape':
				event.preventDefault();
				onclose();
				break;
			case 'Tab':
				// Keep focus in the dialog
				event.preventDefault();
				break;
		}
	}
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="company-switch-backdrop" onclick={onclose} onkeydown={handleKeydown} role="presentation">
	<!-- svelte-ignore a11y_click_events_have_key_events -->
	<div
		class="company-switch-dialog bg-surface dark:bg-gray-800 border border-gray-200 dark:border-gray-700"
		onclick={(e) => e.stopPropagation()}
		role="dialog"
		aria-modal="true"
		aria-labelledby="company-switch-title"
		tabindex="-1"
	>
		<div class="px-4 py-3 border-b border-gray-200 dark:border-gray-700">
			<h2 id="company-switch-title" class="text-base font-semibold text-gray-900 dark:text-gray-50">
				{creating ? t(LOGIN.CREATE_COMPANY) : t(MENU.SWITCH_COMPANY)}
			</h2>
		</div>
		{#if creating}
			<div class="p-4 flex flex-col gap-3 text-sm" data-new-company>
				<label class="flex flex-col gap-1">
					<span class="font-medium text-gray-700 dark:text-gray-300">{t(LOGIN.DISPLAY_NAME)}</span>
					<input
						bind:this={displayNameElement}
						bind:value={newDisplayName}
						oninput={handleDisplayNameInput}
						type="text"
						maxlength="100"
						autocomplete="off"
						disabled={saving}
						placeholder={t(PLC.DISPLAY_NAME_EXAMPLE)}
						class="field-input"
					/>
					<small class="text-gray-500 dark:text-gray-400">{t(LOGIN.DISPLAY_NAME_HELP)}</small>
				</label>
				<label class="flex flex-col gap-1">
					<span class="font-medium text-gray-700 dark:text-gray-300">{t(LOGIN.COMPANY_NAME)}</span>
					<input
						bind:value={newName}
						oninput={handleNameInput}
						type="text"
						maxlength="50"
						autocomplete="off"
						disabled={saving}
						placeholder={t(PLC.COMPANY_NAME_EXAMPLE)}
						class="field-input"
						data-new-company-name
					/>
					<small class="text-gray-500 dark:text-gray-400">{t(LOGIN.COMPANY_NAME_HELP)}</small>
				</label>
				{#if createError}
					<p class="text-red-600" role="alert">{createError}</p>
				{/if}
				<div class="flex justify-end gap-2">
					<button type="button" class="btn btn-secondary" onclick={closeCreate} disabled={saving}>{t(BTN.CANCEL)}</button>
					<button type="button" class="btn btn-primary" onclick={createCompany} disabled={saving}>
						{saving ? t(LOGIN.CREATING) : t(LOGIN.CREATE_COMPANY)}
					</button>
				</div>
			</div>
		{:else}
		<div class="p-3">
			<input
				bind:this={inputElement}
				bind:value={filter}
				oninput={handleInput}
				type="text"
				autocomplete="off"
				placeholder={t(MENU.SWITCH_COMPANY_FILTER)}
				aria-label={t(MENU.SWITCH_COMPANY_FILTER)}
				class="w-full px-2 py-1.5 text-sm rounded-sm border border-gray-300 dark:border-gray-600 bg-surface dark:bg-gray-900 text-gray-900 dark:text-gray-50 focus:outline-hidden focus:border-blue-600 dark:focus:border-blue-400"
			/>
		</div>
		<ul bind:this={listElement} class="max-h-72 overflow-y-auto pb-2" role="listbox">
			{#each filtered as company, i (company.name)}
				<li role="option" aria-selected={i === highlighted}>
					<button
						type="button"
						tabindex="-1"
						disabled={switching}
						onclick={() => choose(company)}
						onmousemove={() => (highlighted = i)}
						class="w-full text-left px-4 py-2 text-sm flex items-center justify-between disabled:opacity-50"
						class:bg-gray-100={i === highlighted}
						class:dark:bg-gray-700={i === highlighted}
						class:text-blue-600={company.name === current}
						class:dark:text-blue-400={company.name === current}
						class:font-medium={company.name === current}
						class:text-gray-700={company.name !== current}
						class:dark:text-gray-300={company.name !== current}
					>
						{companyLabel(company)}
						{#if company.name === current}
							<svg xmlns="http://www.w3.org/2000/svg" class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
								<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7" />
							</svg>
						{/if}
					</button>
				</li>
			{:else}
				<li class="px-4 py-2 text-sm text-gray-500 dark:text-gray-400">{t(MENU.NO_COMPANIES)}</li>
			{/each}
		</ul>
		{#if canCreate}
			<div class="border-t border-gray-200 dark:border-gray-700 px-2 py-1.5">
				<button
					type="button"
					tabindex="-1"
					onclick={openCreate}
					title="Alt+N"
					class="w-full text-left px-2 py-1.5 text-sm rounded-sm text-blue-600 dark:text-blue-400 hover:bg-gray-100 dark:hover:bg-gray-700"
					data-new-company-button
				>
					{t(MENU.NEW_COMPANY)}
				</button>
			</div>
		{/if}
		{/if}
	</div>
</div>

<style>
	@reference '../../../app.css';
	.field-input {
		@apply w-full px-2 py-1.5 text-sm rounded-sm border border-gray-300 bg-surface text-gray-900;
	}
	:global(.dark) .field-input {
		@apply border-gray-600 bg-gray-900 text-gray-50;
	}
	.field-input:focus {
		@apply outline-hidden border-blue-600;
	}
	.company-switch-backdrop {
		position: fixed;
		inset: 0;
		z-index: 60;
		display: flex;
		align-items: flex-start;
		justify-content: center;
		padding-top: 15vh;
		background: rgba(0, 0, 0, 0.4);
	}

	.company-switch-dialog {
		width: 24rem;
		max-width: calc(100vw - 2rem);
		border-radius: 0.375rem;
		box-shadow: 0 10px 25px rgba(0, 0, 0, 0.25);
		outline: none;
	}
</style>
