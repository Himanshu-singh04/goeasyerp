import { describe, it, expect, vi } from 'vitest';
import {
	canNavigateNext,
	canNavigatePrevious,
	createNavigationActions,
	type NavigationState
} from '../navigationHelpers';

const ids = ['C001', 'C002', 'C003'];
const at = (currentRecordIndex: number, recordIds: string[] = ids): NavigationState => ({
	recordIds,
	currentRecordIndex
});

describe('canNavigatePrevious', () => {
	it('is false on the first record', () => {
		expect(canNavigatePrevious(at(0), true)).toBe(false);
	});

	it('is true on a middle record and on the last record', () => {
		expect(canNavigatePrevious(at(1), true)).toBe(true);
		expect(canNavigatePrevious(at(2), true)).toBe(true);
	});

	it('is false in a list of one record', () => {
		expect(canNavigatePrevious(at(0, ['C001']), true)).toBe(false);
	});

	it('is false in an empty list', () => {
		expect(canNavigatePrevious(at(-1, []), true)).toBe(false);
	});

	it('is false when the record is not in the list', () => {
		expect(canNavigatePrevious(at(-1), true)).toBe(false);
	});

	it('is false while the record keys are not loaded', () => {
		expect(canNavigatePrevious(at(1), false)).toBe(false);
		expect(canNavigatePrevious(at(2), false)).toBe(false);
	});
});

describe('canNavigateNext', () => {
	it('is true on the first record and on a middle record', () => {
		expect(canNavigateNext(at(0), true)).toBe(true);
		expect(canNavigateNext(at(1), true)).toBe(true);
	});

	it('is false on the last record', () => {
		expect(canNavigateNext(at(2), true)).toBe(false);
	});

	it('is false in a list of one record', () => {
		expect(canNavigateNext(at(0, ['C001']), true)).toBe(false);
	});

	it('is false in an empty list', () => {
		expect(canNavigateNext(at(-1, []), true)).toBe(false);
	});

	it('is false when the record is not in the list', () => {
		expect(canNavigateNext(at(-1), true)).toBe(false);
	});

	it('is false while the record keys are not loaded', () => {
		expect(canNavigateNext(at(0), false)).toBe(false);
		expect(canNavigateNext(at(1), false)).toBe(false);
	});
});

describe('createNavigationActions', () => {
	const actions = (state: NavigationState) => {
		const navigateToRecord = vi.fn();
		return { navigateToRecord, ...createNavigationActions(() => state, navigateToRecord) };
	};

	it('goes to the first, previous, next and last record from a middle record', () => {
		const a = actions(at(1));
		a.navigateFirst();
		a.navigatePrevious();
		a.navigateNext();
		a.navigateLast();
		expect(a.navigateToRecord.mock.calls).toEqual([['C001'], ['C001'], ['C003'], ['C003']]);
	});

	it('does not go before the first record or past the last record', () => {
		const first = actions(at(0));
		first.navigatePrevious();
		expect(first.navigateToRecord).not.toHaveBeenCalled();

		const last = actions(at(2));
		last.navigateNext();
		expect(last.navigateToRecord).not.toHaveBeenCalled();
	});

	it('does nothing in an empty list', () => {
		const a = actions(at(-1, []));
		a.navigateFirst();
		a.navigatePrevious();
		a.navigateNext();
		a.navigateLast();
		expect(a.navigateToRecord).not.toHaveBeenCalled();
	});

	it('reads the state each time, so it follows the card as it moves', () => {
		let state = at(0);
		const navigateToRecord = vi.fn();
		const { navigateNext } = createNavigationActions(() => state, navigateToRecord);
		navigateNext();
		state = at(1);
		navigateNext();
		expect(navigateToRecord.mock.calls).toEqual([['C002'], ['C003']]);
	});
});
