import { describe, it, expect } from 'vitest';
import { elapsed, toolWindows } from '../codeCoverage.js';

describe('code coverage window', () => {
	it('shows the elapsed time', () => {
		const start = '2026-12-13T10:00:00Z';
		const at = (s: number) => Date.parse(start) + s * 1000;
		expect(elapsed(start, at(0))).toBe('0:00');
		expect(elapsed(start, at(65))).toBe('1:05');
		expect(elapsed(start, at(3725))).toBe('1:02:05');
		expect(elapsed(null, at(5))).toBe('');
		expect(elapsed('nonsense', at(5))).toBe('');
	});

	it('knows the windows the menu may open', () => {
		expect(toolWindows['code-coverage'].url).toBe('/tools/code-coverage');
		expect(toolWindows['unknown']).toBeUndefined();
	});
});
