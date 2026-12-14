/** A production copy loaded into a development container (GET /api/development-copy): the strip
 * on every page says so, and warns once the copy is older than warn_days (it holds real data) */
export interface DevelopmentCopy {
	loaded_at: string; // RFC 3339
	source_version: string;
	warn_days: number;
}

/** Whole days since the copy was loaded (0 on the day itself; never negative) */
export function copyAgeDays(loadedAt: string, now: Date = new Date()): number {
	const loaded = new Date(loadedAt);
	if (isNaN(loaded.getTime())) return 0;
	const days = Math.floor((now.getTime() - loaded.getTime()) / 86_400_000);
	return Math.max(0, days);
}

/** The copy is old enough to ask for it to be deleted */
export function copyNeedsDeleting(copy: DevelopmentCopy, now: Date = new Date()): boolean {
	return copyAgeDays(copy.loaded_at, now) > copy.warn_days;
}
