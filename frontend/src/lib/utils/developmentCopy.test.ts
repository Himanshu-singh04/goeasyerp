import { describe, expect, it } from 'vitest';
import { copyAgeDays, copyNeedsDeleting } from './developmentCopy.js';

describe('development copy', () => {
	const now = new Date('2026-12-14T12:00:00Z');
	it('counts whole days since it was loaded', () => {
		expect(copyAgeDays('2026-12-14T08:00:00Z', now)).toBe(0);
		expect(copyAgeDays('2026-12-13T11:00:00Z', now)).toBe(1);
		expect(copyAgeDays('2026-11-01T12:00:00Z', now)).toBe(43);
		expect(copyAgeDays('2026-12-15T12:00:00Z', now)).toBe(0);
		expect(copyAgeDays('not a date', now)).toBe(0);
	});
	it('asks for deleting after warn_days', () => {
		const copy = { loaded_at: '2026-11-14T12:00:00Z', source_version: '0.1.224', warn_days: 30 };
		expect(copyNeedsDeleting(copy, now)).toBe(false);
		expect(copyNeedsDeleting({ ...copy, loaded_at: '2026-11-13T11:00:00Z' }, now)).toBe(true);
	});
});
