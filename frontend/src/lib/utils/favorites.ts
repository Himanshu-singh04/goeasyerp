// Favorites in the main menu: references to menu entries in the user's order, never copies — the
// caption, the place in the menu and whether the user may open it come from the menu as it is
// now. An entry the menu does not have (its app is disabled, another menu) keeps its place.
import type { MenuGroup, MenuItem } from '#lib/types/pages.js';

export interface Favorite {
	ref: string;
	item: MenuItem;
	path: string[]; // module › sub-menus
}

// What an entry opens and its name's key, e.g. "page:14/purchasers": the same in every language
// and where in the menu the entry is; null: a sub-menu, a separator or an entry that opens nothing
export function favoriteRef(item: MenuItem): string | null {
	if (item.separator || item.items?.length) return null;
	const opens = item.page_id ? `page:${item.page_id}` : item.run_object || (item.window ? `window:${item.window}` : '');
	return opens ? `${opens}/${item.key ?? ''}` : null;
}

// The favorites the menu has, in the user's order
export function favoriteEntries(modules: MenuGroup[], refs: string[]): Favorite[] {
	const wanted = new Set(refs);
	const found = new Map<string, Favorite>();
	const walk = (items: MenuItem[] | undefined, path: string[]) => {
		for (const item of items ?? []) {
			if (item.items?.length) {
				walk(item.items, [...path, item.name ?? '']);
				continue;
			}
			const ref = favoriteRef(item);
			if (ref && wanted.has(ref) && !found.has(ref)) found.set(ref, { ref, item, path });
		}
	};
	for (const m of modules) walk(m.items, [m.name]);
	return refs.flatMap((ref) => found.get(ref) ?? []);
}

export function toggleFavorite(refs: string[], ref: string): string[] {
	return refs.includes(ref) ? refs.filter((r) => r !== ref) : [...refs, ref];
}

// One place up (-1) or down (1) among the favorites shown; those the menu does not have stay
export function moveFavorite(refs: string[], shown: string[], ref: string, step: -1 | 1): string[] {
	const other = shown[shown.indexOf(ref) + step];
	if (!shown.includes(ref) || other === undefined) return refs;
	return refs.map((r) => (r === ref ? other : r === other ? ref : r));
}

// The favorites of a stored preference (its JSON), each once
export function parseFavorites(data: string | undefined): string[] {
	try {
		const items: unknown = JSON.parse(data ?? '{}')?.items;
		return Array.isArray(items) ? [...new Set(items.filter((r): r is string => typeof r === 'string'))] : [];
	} catch {
		return [];
	}
}
