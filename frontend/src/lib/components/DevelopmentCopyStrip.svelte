<script lang="ts">
	// A production copy loaded into a development container (scripts/load-prod-copy.sh): a strip
	// on every page says so — it holds real data — and asks for it to be deleted once it is older
	// than the server's warn_days. Not a toast: it stays as long as the copy does.
	import { api } from '#lib/services/api.js';
	import { t, DEV_COPY } from '#lib/services/i18n.svelte.js';
	import { session, currentLanguage } from '#lib/stores/session.js';
	import { formatDate } from '#lib/utils/fieldHelpers.js';
	import { copyAgeDays, copyNeedsDeleting, type DevelopmentCopy } from '#lib/utils/developmentCopy.js';

	let copyOf = $state<DevelopmentCopy | null>(null);
	let locale = $state('en-US');
	currentLanguage.subscribe((lang) => (locale = lang));

	// asked once per login (the server read it at its start: no database read)
	let asked = false;
	$effect(() => {
		if (!$session.isAuthenticated) {
			asked = false;
			copyOf = null;
			return;
		}
		if (asked) return;
		asked = true;
		api.developmentCopy()
			.then((c) => (copyOf = c ?? null))
			.catch(() => (copyOf = null));
	});

	const old = $derived(copyOf ? copyNeedsDeleting(copyOf) : false);
</script>

{#if copyOf}
	<div class="dev-copy-strip" class:old role="status">
		{#if old}
			{t(DEV_COPY.DELETE, String(copyAgeDays(copyOf.loaded_at)))}
		{:else}
			{t(DEV_COPY.NOTE, copyOf.source_version, formatDate(copyOf.loaded_at.slice(0, 10), locale))}
		{/if}
	</div>
{/if}

<style>
	.dev-copy-strip {
		padding: 0.25rem 1rem;
		font-size: 0.8125rem;
		text-align: center;
		background: rgb(var(--warning-100));
		color: rgb(var(--warning-900));
		border-bottom: 1px solid rgb(var(--warning-300));
	}
	.dev-copy-strip.old {
		background: rgb(var(--danger-100));
		color: rgb(var(--danger-900));
		border-bottom-color: rgb(var(--danger-300));
		font-weight: 600;
	}
	:global(.dark) .dev-copy-strip {
		background: rgb(var(--warning-900) / 0.6);
		color: rgb(var(--warning-100));
		border-bottom-color: rgb(var(--warning-700));
	}
	:global(.dark) .dev-copy-strip.old {
		background: rgb(var(--danger-900) / 0.7);
		color: rgb(var(--danger-100));
		border-bottom-color: rgb(var(--danger-700));
	}
</style>
