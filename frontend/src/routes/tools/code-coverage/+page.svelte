<script lang="ts">
	import { onMount } from 'svelte';
	import { t, CODE_COVERAGE } from '#lib/services/i18n.svelte.js';
	import { api } from '#lib/services/api.js';
	import { formatDateTime } from '#lib/utils/fieldHelpers.js';
	import { currentLanguage } from '#lib/stores/session.js';
	import { elapsed, openPageInMainWindow, type CodeCoverageStatus } from '#lib/utils/codeCoverage.js';

	// Code Coverage, opened from Administration → Code Coverage as a window of its own
	// (window.open): it stays next to the main window, where the user does the work to record.
	// The root layout renders it without the menu bar.

	let status = $state<CodeCoverageStatus | null>(null);
	let error = $state('');
	let busy = $state(false);
	let now = $state(Date.now());
	const locale = $derived($currentLanguage ?? 'en-US');

	async function load() {
		try {
			status = await api.codeCoverageStatus();
			error = '';
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
		}
	}

	async function act(action: 'start' | 'stop') {
		if (busy) return;
		busy = true;
		error = '';
		try {
			status = await api.codeCoverage(action);
			if (action === 'stop') openPageInMainWindow('/pages/929');
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
			await load();
		} finally {
			busy = false;
		}
	}

	function close() {
		window.close();
		if (!window.closed) window.location.href = '/';
	}

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && !busy) {
			event.preventDefault();
			close();
		}
	}

	$effect(() => {
		document.title = `${t(CODE_COVERAGE.TITLE)} – GoEasyERP`;
	});

	onMount(() => {
		window.focus();
		void load();
		// the clock every second; the status (refusals, someone else's recording) every 5 seconds
		const clock = setInterval(() => (now = Date.now()), 1000);
		const poll = setInterval(() => {
			if (!busy) void load();
		}, 5000);
		return () => {
			clearInterval(clock);
			clearInterval(poll);
		};
	});
</script>

<svelte:window onkeydown={handleKeydown} />

<div class="tool-page">
	<header class="tool-header">
		<h1 class="text-xl font-semibold text-gray-900 dark:text-gray-50">{t(CODE_COVERAGE.TITLE)}</h1>
		<button type="button" onclick={close} disabled={busy} class="btn btn-secondary">{t(CODE_COVERAGE.CLOSE)}</button>
	</header>

	{#if error}
		<p class="text-sm text-red-600 dark:text-red-400 mb-3" role="alert" data-error>{error}</p>
	{/if}

	{#if status}
		{#if !status.available && !status.recording}
			<p class="text-sm text-gray-700 dark:text-gray-300" data-unavailable>{t(CODE_COVERAGE.UNAVAILABLE)}</p>
			<p class="text-sm text-gray-500 dark:text-gray-400 mt-2">{status.reason}</p>
		{:else if status.recording && status.mine}
			<div class="recording" data-recording>
				<span class="dot" aria-hidden="true"></span>
				<span class="text-lg font-semibold amount">{t(CODE_COVERAGE.RECORDING, elapsed(status.started_at, now))}</span>
			</div>
			<p class="text-sm text-gray-700 dark:text-gray-300 mt-3">{t(CODE_COVERAGE.HOLD_NOTE)}</p>
			{#if status.refused > 0}
				<p class="text-sm text-gray-500 dark:text-gray-400 mt-1" data-refused>{t(CODE_COVERAGE.REFUSED, String(status.refused))}</p>
			{/if}
			<div class="mt-4">
				<button type="button" class="btn btn-primary" onclick={() => act('stop')} disabled={busy} data-stop>
					{busy ? t(CODE_COVERAGE.STOPPING) : t(CODE_COVERAGE.STOP)}
				</button>
			</div>
		{:else if status.recording}
			<p class="text-sm text-gray-700 dark:text-gray-300" data-recording-other>{t(CODE_COVERAGE.RECORDING_OTHER, status.recorder)}</p>
			<div class="mt-4">
				<button type="button" class="btn btn-secondary" onclick={() => act('stop')} disabled={busy}>{t(CODE_COVERAGE.STOP_OTHER)}</button>
			</div>
		{:else}
			<p class="text-sm text-gray-700 dark:text-gray-300">{t(CODE_COVERAGE.INTRO)}</p>
			<div class="mt-4">
				<button type="button" class="btn btn-primary" onclick={() => act('start')} disabled={busy} data-start>{t(CODE_COVERAGE.START)}</button>
			</div>
		{/if}

		{#if status.last && !(status.recording && status.mine)}
			<section class="last" data-last>
				<p class="text-sm text-gray-700 dark:text-gray-300">
					{t(CODE_COVERAGE.LAST, status.last.recorded_by, String(status.last.objects), String(status.last.lines))}
				</p>
				<p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
					{status.last.started_at ? formatDateTime(status.last.started_at, locale) : ''} – {status.last.stopped_at ? formatDateTime(status.last.stopped_at, locale) : ''}
				</p>
				<div class="flex gap-2 mt-2">
					<button type="button" class="btn btn-secondary" onclick={() => openPageInMainWindow('/pages/929')}>{t(CODE_COVERAGE.SHOW_OBJECTS)}</button>
					<button type="button" class="btn btn-secondary" onclick={() => openPageInMainWindow('/pages/930')}>{t(CODE_COVERAGE.SHOW_LINES)}</button>
				</div>
			</section>
		{/if}
	{/if}
</div>

<style>
	@reference '../../../app.css';
	.tool-page {
		padding: 1.25rem 1.5rem;
		min-height: 100vh;
		background: rgb(var(--page-bg));
	}
	.tool-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		margin-bottom: 1rem;
	}
	.recording {
		display: flex;
		align-items: center;
		gap: 0.6rem;
	}
	.dot {
		width: 0.75rem;
		height: 0.75rem;
		border-radius: 9999px;
		background: rgb(var(--danger-600));
		animation: pulse 1.5s ease-in-out infinite;
	}
	@keyframes pulse {
		50% {
			opacity: 0.35;
		}
	}
	.last {
		margin-top: 1.5rem;
		padding-top: 1rem;
		border-top: 1px solid rgb(var(--gray-200));
	}
	:global(.dark) .last {
		border-top-color: rgb(var(--gray-700));
	}
</style>
