import { describe, it, expect } from 'vitest';
import { favoriteEntries, favoriteRef, moveFavorite, parseFavorites, toggleFavorite } from '../favorites';
import type { MenuGroup } from '#lib/types/pages.js';

const modules: MenuGroup[] = [
	{
		name: 'Sales',
		items: [
			{ name: 'Customers', key: 'customers', page_id: 22, enabled: true },
			{ separator: true },
			{ name: 'Setup', key: 'setup', items: [{ name: 'Salespeople', key: 'salespeople', page_id: 14 }, { name: 'Registers', key: 'registers', page_id: 116 }] }
		]
	},
	{
		name: 'Purchases',
		items: [
			{ name: 'Purchasers', key: 'purchasers', page_id: 14 },
			{ name: 'Registers', key: 'registers', page_id: 116 },
			{ name: 'Vendor - List', key: 'vendor_list', run_object: 'report:301' }
		]
	}
];

describe('favorites', () => {
	it('refers to what an entry opens and its name in no language', () => {
		const items = modules[1].items ?? [];
		expect(items.map(favoriteRef)).toEqual(['page:14/purchasers', 'page:116/registers', 'report:301/vendor_list']);
		expect((modules[0].items ?? []).map(favoriteRef)).toEqual(['page:22/customers', null, null]);
		expect(favoriteRef({ name: 'Coverage', key: 'coverage', window: 'code-coverage' })).toBe('window:code-coverage/coverage');
		expect(favoriteRef({ name: 'Not built', key: 'not_built' })).toBeNull();
	});

	it("gives the favorites in the user's order with their place, each once, without those the menu lacks", () => {
		const found = favoriteEntries(modules, ['report:301/vendor_list', 'page:50200/gone', 'page:116/registers', 'page:14/purchasers']);
		expect(found.map((f) => `${f.path.join('>')}>${f.item.name}`)).toEqual(['Purchases>Vendor - List', 'Sales>Setup>Registers', 'Purchases>Purchasers']);
	});

	it('adds at the end and removes', () => {
		expect(toggleFavorite(['a'], 'b')).toEqual(['a', 'b']);
		expect(toggleFavorite(['a', 'b'], 'a')).toEqual(['b']);
	});

	it('moves among the favorites shown; one the menu lacks keeps its place', () => {
		const refs = ['a', 'gone', 'b', 'c'];
		expect(moveFavorite(refs, ['a', 'b', 'c'], 'b', -1)).toEqual(['b', 'gone', 'a', 'c']);
		expect(moveFavorite(refs, ['a', 'b', 'c'], 'a', -1)).toEqual(refs);
		expect(moveFavorite(refs, ['a', 'b', 'c'], 'c', 1)).toEqual(refs);
		expect(moveFavorite(refs, ['a', 'b', 'c'], 'gone', 1)).toEqual(refs);
	});

	it('reads a stored preference, whatever it holds', () => {
		expect(parseFavorites('{"items":["a","b","a",3]}')).toEqual(['a', 'b']);
		for (const bad of [undefined, '', 'x', 'null', '{"items":5}']) expect(parseFavorites(bad)).toEqual([]);
	});
});
