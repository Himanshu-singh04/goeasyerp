// Code Coverage (Administration → Code Coverage → Record Code Coverage): a window of its own,
// /tools/code-coverage, that starts and stops a recording on a development server built with
// coverage. The results are the pages 929 Code Coverage (objects) and 930 Code Coverage Lines.

export interface CodeCoverageLast {
	recorded_by: string;
	started_at: string | null;
	stopped_at: string | null;
	refused: number;
	objects: number;
	lines: number;
}

export interface CodeCoverageStatus {
	available: boolean; // this server can record (a coverage build, a development database)
	reason: string; // why not
	recording: boolean;
	recorder: string; // the user recording
	mine: boolean; // the recording is this user's
	started_at: string | null;
	refused: number; // other users' requests refused so far
	last?: CodeCoverageLast; // the last stored recording
}

export const CODE_COVERAGE_URL = '/tools/code-coverage';
export const CODE_COVERAGE_WINDOW = 'goeasyerp-code-coverage';

/** The menu entry kinds that open a window of their own (MenuItem.window) and their URLs */
export const toolWindows: Record<string, { url: string; name: string; width: number; height: number }> = {
	'code-coverage': { url: CODE_COVERAGE_URL, name: CODE_COVERAGE_WINDOW, width: 560, height: 520 }
};

/**
 * Opens a tool window (a menu entry's `window`). The window name makes a second call reuse (and
 * raise) the same window. The window is not part of the page that opened it: the user keeps
 * working in the main window while it records.
 */
export function openToolWindow(kind: string): boolean {
	const tool = toolWindows[kind];
	if (!tool) return false;
	const left = Math.max(0, window.screenX + window.outerWidth - tool.width - 40);
	const top = Math.max(0, window.screenY + 80);
	const win = window.open(tool.url, tool.name, `popup=yes,width=${tool.width},height=${tool.height},left=${left},top=${top}`);
	win?.focus();
	return true;
}

/** Elapsed time since start as h:mm:ss (m:ss under an hour) */
export function elapsed(startIso: string | null, now: number): string {
	if (!startIso) return '';
	const start = Date.parse(startIso);
	if (Number.isNaN(start)) return '';
	let s = Math.max(0, Math.floor((now - start) / 1000));
	const h = Math.floor(s / 3600);
	s -= h * 3600;
	const m = Math.floor(s / 60);
	s -= m * 60;
	const ss = String(s).padStart(2, '0');
	return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
}

/** The message a tool window sends the window that opened it to open a page there */
export const OPEN_PAGE_MESSAGE = 'goeasyerp-open-page';

/**
 * Opens a page in the window that opened this tool window (the main window keeps the app);
 * without one (the window was reloaded on its own) in a new tab
 */
export function openPageInMainWindow(path: string) {
	const opener = window.opener as Window | null;
	if (opener && !opener.closed) {
		opener.postMessage({ type: OPEN_PAGE_MESSAGE, path }, window.location.origin);
		return;
	}
	window.open(path, '_blank');
}
