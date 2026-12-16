<script lang="ts">
	import { t, DLG } from '#lib/services/i18n.svelte.js';

	/**
	 * A file field of a dialog: the chosen file's name and a Browse… button that opens the
	 * browser's file selection (the native file input stays hidden — its look differs per browser
	 * and had no clear button). Picking a file, also the same one again, calls onpick.
	 */
	interface Props {
		/** id of the Browse button, for the field's label */
		id: string;
		/** file types the selection offers (e.g. ".csv,.txt") */
		accept?: string;
		onpick: (file: File | undefined) => void;
	}

	let { id, accept, onpick }: Props = $props();

	let fileInput: HTMLInputElement | undefined = $state();
	let fileName = $state('');

	function browse() {
		fileInput?.click();
	}

	function changed(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return; // the selection was cancelled: keep the file chosen before
		fileName = file.name;
		onpick(file);
		// the same file picked again must start again
		input.value = '';
	}
</script>

<div class="file-picker">
	<input
		type="text"
		class="file-name"
		readonly
		tabindex="-1"
		value={fileName || t(DLG.NO_FILE)}
		class:empty={!fileName}
		onclick={browse}
		aria-hidden="true"
	/>
	<button {id} type="button" class="btn btn-secondary browse-button" onclick={browse}>{t(DLG.BROWSE)}</button>
	<input
		bind:this={fileInput}
		id="{id}-file"
		type="file"
		class="file-hidden"
		tabindex="-1"
		accept={accept || undefined}
		onchange={changed}
	/>
</div>

<style>
	@reference '../../app.css';

	.file-picker {
		@apply flex items-stretch gap-2 w-full;
	}
	.file-name {
		@apply flex-1 min-w-0 px-3 py-2 text-sm border border-gray-300 rounded-md cursor-pointer;
		@apply bg-surface text-gray-900;
		text-overflow: ellipsis;
	}
	.file-name.empty {
		@apply text-gray-500;
	}
	.file-name:focus {
		outline: none;
	}
	:global(.dark) .file-name {
		background-color: rgb(var(--gray-700));
		border-color: rgb(var(--gray-600));
		color: rgb(var(--gray-100));
	}
	.browse-button {
		@apply px-3 py-2 text-sm whitespace-nowrap rounded-md;
	}
	.file-hidden {
		display: none;
	}
</style>
