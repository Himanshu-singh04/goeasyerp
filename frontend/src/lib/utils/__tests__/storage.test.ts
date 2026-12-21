import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getBoolean, getJson, getString, remove, setBoolean, setJson, setString } from '../storage';

vi.mock('$app/env', () => ({ browser: true }));

describe('browser preferences', () => {
	beforeEach(() => localStorage.clear());
	afterEach(() => vi.restoreAllMocks());

	it('returns the caller’s default for a missing key', () => {
		expect(getJson('layout', ['name'])).toEqual(['name']);
		expect(getString('sort', 'date')).toBe('date');
		expect(getBoolean('compact', true)).toBe(true);
	});

	it('round-trips a JSON layout', () => {
		const layout = { columns: ['date', 'total'], widths: [90, 120] };
		setJson('layout', layout);
		expect(getJson('layout', {})).toEqual(layout);
	});

	it('keeps an empty string rather than substituting the default', () => {
		setString('filter', '');
		expect(getString('filter', 'all')).toBe('');
	});

	it.each([true, false])('round-trips the boolean %s', (value) => {
		setBoolean('compact', value);
		expect(getBoolean('compact', !value)).toBe(value);
	});

	it('removes only the selected preference', () => {
		setString('sort', 'date');
		setString('filter', 'open');
		remove('sort');
		expect(getString('sort')).toBeNull();
		expect(getString('filter')).toBe('open');
	});

	it('falls back when a saved layout is not valid JSON', () => {
		vi.spyOn(console, 'error').mockImplementation(() => {});
		localStorage.setItem('layout', '{');
		expect(getJson('layout', ['date'])).toEqual(['date']);
	});

	it('falls back when the browser refuses to read', () => {
		localStorage.setItem('layout', '["name"]');
		vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.spyOn(Storage.prototype, 'getItem').mockImplementationOnce(() => {
			throw new DOMException('Storage unavailable', 'SecurityError');
		});
		expect(getJson('layout', ['date'])).toEqual(['date']);
	});

	it('keeps the previous layout when the browser rejects a write', () => {
		localStorage.setItem('layout', '["date"]');
		vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.spyOn(Storage.prototype, 'setItem').mockImplementationOnce(() => {
			throw new DOMException('Storage full', 'QuotaExceededError');
		});
		setJson('layout', ['total']);
		expect(localStorage.getItem('layout')).toBe('["date"]');
	});
});
