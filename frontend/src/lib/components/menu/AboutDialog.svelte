<script lang="ts">
	// About GoEasyERP (user menu): the product, the version the server runs, the website, the
	// release notes, support by e-mail and the licence (the LICENSE file as the server ships it)
	import Modal from '#lib/components/Modal.svelte';
	import Wordmark from '#lib/components/brand/Wordmark.svelte';
	import { t, MENU, ABOUT, BTN, ERR } from '#lib/services/i18n.svelte.js';
	import { api } from '#lib/services/api.js';
	import { supportMailto, displayUrl, type AboutInfo } from '#lib/utils/about.js';
	import { onMount } from 'svelte';

	interface Props {
		onclose: () => void;
	}
	let { onclose }: Props = $props();

	let about = $state<AboutInfo | null>(null);
	let error = $state('');

	onMount(async () => {
		try {
			about = await api.getAbout();
		} catch (err: any) {
			error = err?.message || t(ERR.GENERIC);
		}
	});
</script>

<Modal open={true} {onclose} title={t(MENU.ABOUT)}>
	<div class="about" data-about>
		<div class="dialog-header">
			<h2 id="modal-title" class="dialog-title">{t(MENU.ABOUT)}</h2>
			<button type="button" class="close-btn" onclick={onclose} aria-label={t(BTN.CLOSE)}>×</button>
		</div>

		<div class="product">
			<Wordmark height="2rem" />
			<p class="tagline">{t(ABOUT.TAGLINE)}</p>
			<p>{t(ABOUT.DESCRIPTION)}</p>
		</div>

		{#if error}
			<p class="error" role="alert">{error}</p>
		{:else if about}
			<dl class="facts">
				<dt>{t(ABOUT.VERSION)}</dt>
				<dd data-about-version>{about.version}</dd>
				{#if about.build > 0}
					<dt>{t(ABOUT.BUILD)}</dt>
					<dd>{about.build}</dd>
				{/if}
				<dt>{t(ABOUT.WEBSITE)}</dt>
				<dd><a href={about.website} target="_blank" rel="noopener noreferrer">{displayUrl(about.website)}</a></dd>
			</dl>
			<p><a href={about.release_notes_url} target="_blank" rel="noopener noreferrer">{t(ABOUT.RELEASE_NOTES)}</a></p>

			<h3>{t(ABOUT.SUPPORT)}</h3>
			<p>{t(ABOUT.SUPPORT_TEXT)}</p>
			<p>
				<a href={supportMailto(about.contact_email, t(ABOUT.MAIL_SUBJECT, about.version))} data-about-support>
					{about.contact_email}
				</a>
			</p>

			<h3>{t(ABOUT.LICENSE)}</h3>
			<p>{t(ABOUT.LICENSE_TEXT)}</p>
			<pre class="license" tabindex="0">{about.license}</pre>
		{/if}

		<div class="buttons">
			<button type="button" class="btn btn-primary" onclick={onclose}>{t(BTN.CLOSE)}</button>
		</div>
	</div>
</Modal>

<style>
	@reference '../../../app.css';
	.about {
		@apply p-6 flex flex-col gap-2 text-sm text-fg;
		width: min(36rem, calc(100vw - 2rem));
	}
	.dialog-header {
		@apply flex items-center justify-between mb-2;
	}
	.dialog-title {
		@apply text-xl font-bold text-heading;
	}
	:global(.dark) .dialog-title {
		@apply text-blue-400;
	}
	.close-btn {
		@apply text-2xl leading-none px-2 text-gray-500 hover:text-gray-900;
	}
	:global(.dark) .close-btn {
		@apply text-gray-400 hover:text-gray-50;
	}
	.product {
		@apply flex flex-col gap-1 mb-2;
	}
	.tagline {
		@apply font-semibold mt-2;
	}
	.facts {
		@apply grid gap-x-4 gap-y-1;
		grid-template-columns: max-content 1fr;
	}
	dt {
		@apply text-gray-500;
	}
	h3 {
		@apply text-base font-semibold text-heading mt-3;
	}
	:global(.dark) h3 {
		@apply text-gray-100;
	}
	a {
		@apply text-blue-600 underline;
	}
	:global(.dark) a {
		@apply text-blue-400;
	}
	.license {
		@apply text-xs p-3 bg-page border border-gray-300 rounded-md overflow-auto whitespace-pre-wrap;
		font-family: var(--font-mono);
		max-height: 12rem;
	}
	:global(.dark) .license {
		@apply border-gray-600;
	}
	.error {
		@apply text-sm text-red-600;
	}
	.buttons {
		@apply flex justify-end gap-2 mt-3;
	}
</style>
