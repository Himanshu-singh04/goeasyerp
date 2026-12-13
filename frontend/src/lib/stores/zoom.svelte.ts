// Zoom (Ctrl+F8): a side panel with every field of the record the cursor is on. Pages register
// themselves as sources (a list: its cursor row; a card: its record); the panel shows the source
// the keyboard focus is in — a card's lines inside the card, a modal card over its list — and
// otherwise the one registered last.
import type { TableFilter } from '#lib/types/api.js';
import { api } from '#lib/services/api.js';

/** The record a source shows: its table (registry name), full key and the FlowFilters set */
export interface ZoomTarget {
	table: string;
	key: string;
	flowFilters?: TableFilter[];
	/** changes when the record was saved or read again: the panel reads it again */
	version?: unknown;
}

interface ZoomSource {
	id: number;
	element: () => HTMLElement | null | undefined;
	target: () => ZoomTarget | null;
}

const MIN_WIDTH = 260;
const MAX_WIDTH = 900;
const DEFAULT_WIDTH = 380;
const STORAGE_KEY = 'zoom-panel';
// User Preferences: page 0 (no page), type ZOOM — the panel's state follows the user
const PREF_PAGE = 0;
const PREF_TYPE = 'ZOOM';
const PREF_NAME = 'DEFAULT';

let nextId = 1;

class ZoomState {
	open = $state(false);
	width = $state(DEFAULT_WIDTH);
	sources = $state<ZoomSource[]>([]);
	activeId = $state<number | null>(null);
	private loaded = false;
	// the user opened, closed or resized the panel in this session: the saved state read later
	// does not undo it
	private changedHere = false;
	private saveTimer: ReturnType<typeof setTimeout> | undefined;

	/** The source shown: the active one while it is registered, else the one registered last */
	get active(): ZoomSource | undefined {
		return this.sources.find((s) => s.id === this.activeId) ?? this.sources[this.sources.length - 1];
	}

	/** Registers a page as a source; the function returned removes it */
	register(element: ZoomSource['element'], target: ZoomSource['target']): () => void {
		const source: ZoomSource = { id: nextId++, element, target };
		this.sources = [...this.sources, source];
		return () => {
			this.sources = this.sources.filter((s) => s.id !== source.id);
			if (this.activeId === source.id) this.activeId = null;
		};
	}

	/** The focus moved: the source it is in becomes the active one (the innermost: registered last) */
	focusMoved(target: EventTarget | null) {
		if (!(target instanceof Node)) return;
		for (let i = this.sources.length - 1; i >= 0; i--) {
			const el = this.sources[i].element();
			if (el && el.contains(target)) {
				this.activeId = this.sources[i].id;
				return;
			}
		}
	}

	toggle() {
		this.setOpen(!this.open);
	}

	setOpen(open: boolean) {
		this.changedHere = true;
		this.open = open;
		this.persist();
	}

	setWidth(width: number) {
		this.changedHere = true;
		this.width = Math.round(Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, width)));
		this.persist();
	}

	/** The state kept in this browser at once, then the user's saved state from the server once */
	async load(userId: string | undefined) {
		try {
			const local = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null');
			if (local) this.apply(local);
		} catch {
			/* a damaged entry: the defaults */
		}
		if (this.loaded || !userId) return;
		this.loaded = true;
		try {
			const prefs = await api.getPreferences(PREF_PAGE, PREF_TYPE);
			const saved = prefs.find((p) => p.preference_name === PREF_NAME);
			if (saved && !this.changedHere) this.apply(JSON.parse(saved.preference_data));
		} catch {
			/* not logged in yet, or offline: the browser's state stays */
		}
	}

	private apply(data: { open?: unknown; width?: unknown }) {
		if (typeof data.open === 'boolean') this.open = data.open;
		if (typeof data.width === 'number') this.width = Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, data.width));
	}

	private persist() {
		const data = { open: this.open, width: this.width };
		try {
			localStorage.setItem(STORAGE_KEY, JSON.stringify(data));
		} catch {
			/* storage full or blocked */
		}
		clearTimeout(this.saveTimer);
		this.saveTimer = setTimeout(() => {
			api.savePreference(PREF_PAGE, PREF_TYPE, PREF_NAME, data).catch(() => {});
		}, 500);
	}
}

export const zoom = new ZoomState();
export const ZOOM_KEY = 'Ctrl+F8';
