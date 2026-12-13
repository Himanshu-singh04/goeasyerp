import { describe, it, expect, beforeEach, vi } from 'vitest';

const getPreferences = vi.fn(async () => [] as { preference_name: string; preference_data: string }[]);
vi.mock('#lib/services/api.js', () => ({
	api: { getPreferences: (...args: unknown[]) => getPreferences(...(args as [])), savePreference: vi.fn(async () => {}) }
}));

const { zoom } = await import('./zoom.svelte.js');

describe('zoom sources', () => {
	beforeEach(() => {
		zoom.sources = [];
		zoom.activeId = null;
		document.body.innerHTML = '';
	});

	function element(id: string, parent: HTMLElement = document.body) {
		const el = document.createElement('div');
		el.id = id;
		el.tabIndex = 0;
		parent.appendChild(el);
		return el;
	}

	it('shows the source registered last while the focus is in none', () => {
		const list = element('list');
		const modal = element('modal');
		zoom.register(() => list, () => ({ table: 'Customer', key: 'C1' }));
		zoom.register(() => modal, () => ({ table: 'Customer', key: 'C2' }));
		expect(zoom.active?.target()?.key).toBe('C2');
	});

	it('follows the focus, the innermost source first (a card and its lines)', () => {
		const card = element('card');
		const lines = element('lines', card);
		const field = element('field', card);
		zoom.register(() => card, () => ({ table: 'Sales_Header', key: '1,SO1' }));
		zoom.register(() => lines, () => ({ table: 'Sales_Line', key: '1,SO1,10000' }));
		zoom.focusMoved(lines);
		expect(zoom.active?.target()?.table).toBe('Sales_Line');
		zoom.focusMoved(field);
		expect(zoom.active?.target()?.table).toBe('Sales_Header');
		// the focus outside every source (the menu bar): the last active one stays
		zoom.focusMoved(document.body);
		expect(zoom.active?.target()?.table).toBe('Sales_Header');
	});

	it('falls back to the last source when the active one goes', () => {
		const list = element('list');
		const card = element('card');
		zoom.register(() => list, () => ({ table: 'Customer', key: 'C1' }));
		const remove = zoom.register(() => card, () => ({ table: 'Customer', key: 'C9' }));
		zoom.focusMoved(card);
		remove();
		expect(zoom.active?.target()?.key).toBe('C1');
	});

	it('keeps the width within its bounds', () => {
		zoom.setWidth(10);
		expect(zoom.width).toBe(260);
		zoom.setWidth(5000);
		expect(zoom.width).toBe(900);
	});

	it('a saved state that arrives late does not undo what the user just did', async () => {
		let answer: (v: { preference_name: string; preference_data: string }[]) => void = () => {};
		getPreferences.mockImplementationOnce(() => new Promise((resolve) => (answer = resolve)));
		zoom.open = false;
		(zoom as unknown as { changedHere: boolean }).changedHere = false; // a new session
		const loading = zoom.load('ZOOMTEST');
		zoom.setOpen(true); // Ctrl+F8 before the saved state came
		answer([{ preference_name: 'DEFAULT', preference_data: JSON.stringify({ open: false, width: 500 }) }]);
		await loading;
		expect(zoom.open).toBe(true);
	});

	it('the saved state applies when the user has not changed anything yet', async () => {
		getPreferences.mockImplementationOnce(async () => [{ preference_name: 'DEFAULT', preference_data: JSON.stringify({ open: true, width: 500 }) }]);
		zoom.open = false;
		(zoom as unknown as { changedHere: boolean; loaded: boolean }).changedHere = false;
		(zoom as unknown as { loaded: boolean }).loaded = false;
		await zoom.load('ZOOMTEST');
		expect(zoom.open).toBe(true);
		expect(zoom.width).toBe(500);
	});
});
