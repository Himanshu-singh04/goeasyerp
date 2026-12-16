// The user's favorites in the main menu, the same in every company: kept on the server (User
// Preferences, type FAVORITES), saved at every change.
import { api } from '#lib/services/api.js';
import { t, HOME } from '#lib/services/i18n.svelte.js';
import { parseFavorites } from '#lib/utils/favorites.js';
import { toast } from './toast';

const TYPE = 'FAVORITES';
const NAME = 'DEFAULT';

// null until they are loaded: then nothing can be changed, so a failed load never overwrites them
let refs = $state.raw<string[] | null>(null);
let saved: string[] = [];
let saving = false;

export const favorites = {
	get refs(): string[] {
		return refs ?? [];
	},
	get loaded(): boolean {
		return refs !== null;
	}
};

export async function loadFavorites() {
	const before = refs;
	try {
		const rows = await api.getPreferences(0, TYPE);
		const stored = parseFavorites(rows.find((r) => r.preference_name === NAME)?.preference_data);
		if (saving || refs !== before) return; // changed meanwhile: those are newer
		saved = stored;
		refs = stored;
	} catch {
		if (refs === null) toast.error(t(HOME.FAVORITES_LOAD_FAILED));
	}
}

// Shown at once; saved one request after the other, the last change last
export async function setFavorites(next: string[]) {
	if (refs === null) return;
	refs = next;
	if (saving) return;
	saving = true;
	try {
		while (refs !== saved) {
			const sending: string[] = refs;
			await api.savePreference(0, TYPE, NAME, { items: sending });
			saved = sending;
		}
	} catch {
		refs = saved;
		toast.error(t(HOME.FAVORITES_SAVE_FAILED));
	} finally {
		saving = false;
	}
}
