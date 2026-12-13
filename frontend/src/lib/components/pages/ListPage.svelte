<script lang="ts">
	import { assignMnemonics, menuShortcut, takenMenuLetters } from '#lib/utils/mnemonics.js';
	import { fillerRowCount, roomBelowRows } from '#lib/utils/fillerRows.js';
	import { fileActionPath, openFile } from '#lib/utils/fileAction.js';
	import { rootFontScale, scaledWidth, watchRootLayout } from '#lib/utils/fontScale.js';
	import type { PageDefinition, Field } from '#lib/types/pages.js';
	import { navigationQuery, type NavigationQuery } from '#lib/utils/recordNavigation.js';
	import type { TableFilter, LookupData, DialogResult, ListOptions } from '#lib/types/api.js';
	import { pageNavigator } from '#lib/utils/pageNavigator.js';
	import { toast } from '#lib/stores/toast.js';
	import { confirm } from '#lib/stores/confirm.js';
	import { t, MSG, ERR, DLG, BTN, LIST, HOME, ZOOM } from '#lib/services/i18n.svelte.js';
	import { zoom, ZOOM_KEY, type ZoomTarget } from '#lib/stores/zoom.svelte.js';
	import { formatShortcut } from '#lib/utils/shortcutDisplay.svelte.js';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import ModalCardPage from './ModalCardPage.svelte';
	import PageRenderer from './PageRenderer.svelte';
	import PageFrames from './PageFrames.svelte';
	import ActionMenu from '../ActionMenu.svelte';
	import MenuPanel from '../MenuPanel.svelte';
	import ActionButton from '../ActionButton.svelte';
	import { newLineNo, newLineNoAbove } from '#lib/utils/autoSplitKey.js';
	import type { FixedFilter } from '#lib/types/api.js';
	import type { RequestDataItem, RequestInputField, Action, MenuEntry } from '#lib/types/pages.js';
	import LookupDropdown from './LookupDropdown.svelte';
	import OptionDropdown from './OptionDropdown.svelte';
	import CustomizeFieldsModal from './CustomizeFieldsModal.svelte';
	import FilterPane from './FilterPane.svelte';
	import ConfirmModal from '../ConfirmModal.svelte';
	import Modal, { isModalOpen, isInTopModal } from '../Modal.svelte';
	import ProgressModal from '../ProgressModal.svelte';
	import { startJob, type SyncJobResult, type ErrorDetails } from '#lib/services/jobs.js';
	import { printoutOf, downloadBlob } from '#lib/utils/printout.js';
	import { exportSelection, type ExportFormat } from '#lib/utils/listExport.js';
	import { toDecimalInput, fromDecimalInput } from '#lib/utils/regional.js';
	import { headerFieldInput, headerValueTyped } from '#lib/utils/headerFields.js';
	import { captionWithBreaks, longestCaptionWord } from '#lib/utils/columnHeader.js';
	import { apiFieldFilters } from '#lib/utils/flowFilter.js';
	import DateInput from '../DateInput.svelte';
	import ObjectRunner from '../ObjectRunner.svelte';
	import { shortcuts, normalizeShortcut, getShortcutKey, commonShortcuts } from '#lib/utils/shortcuts.js';
	import { cn } from '#lib/utils/cn.js';
	import { api } from '#lib/services/api.js';
	import { currentUser } from '#lib/stores/user.js';
	import { companySwitchOpen } from '#lib/stores/companySwitch.js';
	import { get } from 'svelte/store';
	import { getFieldCaption, formatValue, formatOptionValue, formatLookupValue, isAdvancedLookup, isItemVisible, isDateType, isDateTimeType, isDecimalType, isNumberType, isCodeType, formatDate, formatDateTime, formatDecimal, cellStyle, lookupFor, toDateTimeInput, fromDateTimeInput, type ItemCustomization } from '#lib/utils/fieldHelpers.js';
	import { currentLanguage, currentCompany } from '#lib/stores/session.js';
	import { loadPageCustomizations, savePageCustomizations, loadColumnWidths, saveColumnWidths, loadRowNumbersPreference, saveRowNumbersPreference, layoutVersion } from '#lib/utils/customizationStorage.js';
	import { onMount, tick, untrack } from 'svelte';
	import { withReturn } from '#lib/utils/returnUrl.js';
	import { runPagePath, openPagePath, filteredPagePath } from '#lib/utils/runPage.js';
	import { apiFlowFilters } from '#lib/utils/flowFilter.js';
	import ColumnHeaderMenu, { type ColumnMenuItem } from './ColumnHeaderMenu.svelte';
	import { keyValuesFromFilters, loadClipboard, recordsToPaste, saveClipboard, singleValueFilters } from '#lib/utils/recordClipboard.js';
	import { filterValueFor, hideColumn, moveColumn, withFilter, withoutFilter } from '#lib/utils/columnHeader.js';
	import { moveCursor, ROW_SELECTOR, type CursorMove } from '#lib/utils/listCursor.js';
	import { copyText, rowsToTsv } from '#lib/utils/clipboard.js';
	import {
		emptySelection,
		isMultiSelection,
		isSelected,
		rangeKeys,
		selectAll,
		selectionCount,
		selectRange,
		toggleKey,
		type ListSelection
	} from '#lib/utils/selection.js';
	import { needsShift, windowOffsetFor, windowSize, type ListWindowRequest } from '#lib/utils/listWindow.js';
	import { getRecordId, getRecordKey, getPrimaryKeyField, getPrimaryKeyFields, recordKeyText, deepCopy, hasRecordChanged, changedFields, canInsertNewRecord, hasUserEdits, sameFieldValue, shouldInsertNewRecord, stripInternalFields, findSelectedRecord, applyServerValues, newRecordContext, rowFieldEditable, rowFieldVisible } from '#lib/utils/recordHelpers.js';

	interface Props {
		page: PageDefinition;
		records?: Array<Record<string, any>>;
		captions?: Record<string, string>;
		fieldTypes?: Record<string, string>; // Field type metadata (e.g., "bool", "code", "text")
		options?: Record<string, Record<string, string>>; // Option field values (enum lookups)
		lookups?: Record<string, LookupData>; // Table relation lookup values
		currentFilters?: TableFilter[];
		// FlowFilters as typed (e.g. Date Filter): the list's FlowFields and the modal card use them
		currentFlowFilters?: TableFilter[];
		// Windowed loading (PageRenderer): records is a window of the list starting at
		// windowOffset; total counts all matching records; onwindow loads another window
		total?: number;
		windowOffset?: number;
		onwindow?: (request: ListWindowRequest) => Promise<void>;
		// Opened from a drilldown/card action: Esc and the close button go back here
		returnUrl?: string;
		// Record to select when the list opens (returning from a drilldown)
		initialSelectKey?: string;
		initialOpenCard?: boolean; // open the selected record's modal card (back from a card action)
		startNew?: boolean; // opened from a lookup's New: start a new record at once
		// Esc and the close button call this instead of leaving the page (RunModal: cancel;
		// subpage: back to the card)
		onclose?: () => void;
		// Opened from a codeunit (RunModal): Enter, a double-click or a click on the key picks the
		// record (onrowclick) instead of opening its card
		pickOnEnter?: boolean;
		// Shown inside a card (subpage): its shortcuts work only while the cursor is in it, it
		// never takes the focus by itself
		subpage?: boolean;
		// A subpage of a card in edit mode: a click goes into the clicked cell and the blank row
		// at the end starts a new line (the card's Edit opens the lines for editing)
		editOnClick?: boolean;
		// Fixed filters (a subpage's link to its card): every query has them, the user cannot
		// change them; new records get their values (newRecordDefaults)
		fixedFilters?: FixedFilter[];
		newRecordDefaults?: Record<string, any>;
		// The page's parameters (a page opened from code): its functions read them
		pageParams?: Record<string, string>;
		// The record the cursor is on (RunModal lookup: OK picks it)
		oncurrent?: (record: Record<string, any> | undefined) => void;
		onaction?: (actionName: string, record?: Record<string, any>) => void;
		// Open the card page of a record; navigation = the list's query for the card's record navigation
		onrowclick?: (record: Record<string, any>, navigation?: NavigationQuery) => void;
		onsave?: (record: Record<string, any>, isNew: boolean) => Promise<void>;
		ondelete?: (record: Record<string, any>) => Promise<void>;
		// Delete the selected records (multi-select): keys, or all with the list's query
		onbulkdelete?: (request: { keys?: string[]; all?: boolean; confirm_count?: number }, count: number) => Promise<void>;
		// Insert copied records (Ctrl+V, copy_paste_allowed); returns the inserted keys
		onpaste?: (records: Record<string, unknown>[]) => Promise<string[]>;
		onfilter?: (filters: TableFilter[], flowFilters: TableFilter[]) => void;
	}

	let {
		page,
		records = [],
		captions = {},
		fieldTypes = {},
		options = {},
		lookups = {},
		currentFilters = [],
		currentFlowFilters = [],
		total = records.length,
		windowOffset = 0,
		onwindow,
		returnUrl,
		initialSelectKey,
		initialOpenCard = false,
		startNew = false,
		onclose,
		pickOnEnter = false,
		subpage = false,
		editOnClick = false,
		fixedFilters = [],
		newRecordDefaults = {},
		pageParams = {},
		oncurrent,
		onaction,
		onrowclick,
		onsave,
		ondelete,
		onbulkdelete,
		onpaste,
		onfilter
	}: Props = $props();

	// Where the pages it opens go: the browser, or the page frame it is in
	const pageNav = pageNavigator();

	// Get primary key field name from page definition
	const primaryKeyField = $derived(getPrimaryKeyField(page));
	// Get all primary key fields (supports composite keys for delayed insert)
	const primaryKeyFieldsList = $derived(getPrimaryKeyFields(page));

	// Customization state
	let customizeModalOpen = $state(false);
	let columnCustomizations = $state<Record<string, ItemCustomization>>({});

	// Filter pane state
	let filterPaneOpen = $state(false);

	// Quick search state
	let searchQuery = $state('');
	let searchInputElement = $state<HTMLInputElement | null>(null); // none in a subpage

	// A subpage's blank rows below its lines (classic look; utils/fillerRows.ts): as many as fit
	// below the last line, none when the lines fill the subpage (it scrolls) or more are not loaded
	let tableContainerElement = $state<HTMLDivElement | null>(null);
	let fillerRows = $state(0);
	$effect(() => {
		const container = tableContainerElement;
		if (!subpage || !container) return;
		let frame = 0;
		const measure = () => {
			cancelAnimationFrame(frame);
			frame = requestAnimationFrame(() => {
				const { room, rowHeight } = roomBelowRows(container);
				const count = moreBelow ? 0 : fillerRowCount(room, rowHeight);
				if (count !== fillerRows) fillerRows = count;
			});
		};
		const observer = new ResizeObserver(measure);
		observer.observe(container);
		const table = container.querySelector('table');
		if (table) observer.observe(table);
		measure();
		return () => {
			cancelAnimationFrame(frame);
			observer.disconnect();
		};
	});

	// Sort state
	let sortField = $state<string | null>(null);
	let sortDirection = $state<'asc' | 'desc'>('asc');

	// Column resize state
	let isResizing = $state(false);
	let resizeField = $state<string | null>(null);
	let resizeStartX = $state(0);
	let resizeStartWidth = $state(0);
	let columnWidths = $state<Record<string, number>>({});

	// Row numbers state
	let showRowNumbers = $state(false);

	// 3-state cell model: navigation → cell-selected → cell-editing
	let cellState = $state<'navigation' | 'cell-selected' | 'cell-editing'>('navigation');
	let cellEditSnapshot = $state<any>(undefined); // value before editing, for Escape revert
	let editableActive = $state(false); // whether editableRecords is initialized

	// Editable copy of records for edit mode (to avoid mutating props)
	let editableRecords = $state<Array<Record<string, any>>>([]);

	// Derived state helpers
	const isNavigation = $derived(cellState === 'navigation');
	const isCellSelected = $derived(cellState === 'cell-selected');
	const isCellEditing = $derived(cellState === 'cell-editing');

	// Locale for date formatting (subscribe to currentLanguage store)
	let locale = $state('en-US');
	currentLanguage.subscribe((lang) => { locale = lang; });

	// Decimal places of the repeater's decimal fields (table YAML decimal_places)
	const decimalPlaces = $derived(
		Object.fromEntries((page.page.layout.repeater?.fields ?? []).map((f) => [f.source, f.decimal_places]))
	);

	/** Format a cell value with date/datetime awareness */
	function formatCellValue(value: any, fieldSource: string): string {
		const ft = fieldTypes[fieldSource];
		if (isDateType(ft)) return formatDate(String(value ?? ''), locale);
		if (isDateTimeType(ft)) return formatDateTime(String(value ?? ''), locale);
		return formatDecimal(value, decimalPlaces[fieldSource]);
	}

	/** Get the HTML input type for a cell-editing field */
	function getCellInputType(field: Field): string {
		if (field.masked) return 'password'; // secret: typed without showing it
		const ft = fieldTypes[field.source];
		if (isDateTimeType(ft)) return 'datetime-local';
		return 'text';
	}

	// Dialog state (for codeunit results)
	let dialogOpen = $state(false);
	// The page a codeunit's result opens after its message box (open_page)
	let pendingOpen: string | null = null;
	function openPending() {
		const path = pendingOpen;
		pendingOpen = null;
		if (path) pageNav.open(path);
	}
	function closeDialog() {
		dialogOpen = false;
		dialogData = null;
		openPending();
	}
	let dialogData = $state<DialogResult | null>(null);

	// Progress modal state (for codeunits with progress)
	let progressModalOpen = $state(false);
	// A page the running codeunit opened (RunModal): shown in a modal until the user closes it
	let runPage = $state<{
		pageId: number;
		filters: import('#lib/types/api.js').TableFilter[];
		select?: string;
		lookupMode: boolean;
		flowFilters?: import('#lib/types/api.js').TableFilter[]; // the record's FlowFilters (SetTableView)
		fixedFilters?: import('#lib/types/api.js').FixedFilter[]; // its filters of the groups other than 0 (kept)
		params?: Record<string, string>; // the page's parameters (Page.SetParam)
		respond: (values: Record<string, string> | null) => void;
	} | null>(null);
	let progressTitle = $state(t(MSG.PROCESSING));
	let progressValue = $state(0);
	let progressMessage = $state('');
	let progressError = $state('');
	let progressErrorDetails = $state<ErrorDetails | null>(null); // what lies behind the error (Show Entries)
	let progressConfirmMode = $state(false);
	let progressConfirmMessage = $state('');
	let confirmResponseCallback: ((response: boolean) => void) | undefined = $state(undefined);

	// Input dialog state (for codeunits requesting user input)
	let progressInputMode = $state(false);
	let progressInputDataItems = $state<RequestDataItem[]>([]); // a report's request page
	let progressOptionsCaption = $state(''); // … and the heading of its options
	let progressPrinted = $state(false); // a printed report's request page
	let progressDefaultOutput = $state('preview'); // its first output (Printer Selection)
	let progressInputFields = $state<RequestInputField[]>([]);
	let inputResponseCallback: ((values: Record<string, string> | null) => void) | undefined = $state(undefined);

	// Rows shown: the loaded window of the list. Search and sort run on the server
	// (PageRenderer), over all records; editableRecords is the window's editable copy.
	const displayRecords = $derived(editableActive ? editableRecords : records);

	// More records exist after the loaded window
	const moreBelow = $derived(windowOffset + records.length < total);

	// Window position `index` is the last row of the whole list (new rows the user is
	// entering count too): moving down from it creates a new row
	function isLastRow(index: number): boolean {
		return index >= displayRecords.length - 1 && !moreBelow;
	}

	// A user-edited new row that is not inserted yet (Record Entry): the window must not
	// be replaced while it exists, or the user's input would be lost
	function hasUncommittedNewRow(): boolean {
		return editableActive && editableRecords.some((r) => r._isNew && !isEmptyNewRecord(r));
	}

	// Window loads run one at a time; a caller arriving during a load waits for it
	let windowLoad: Promise<void> | null = null;
	async function loadWindow(request: ListWindowRequest) {
		while (windowLoad) await windowLoad;
		windowLoad = (async () => {
			await onwindow?.(request);
			await tick();
		})();
		try {
			await windowLoad;
		} finally {
			windowLoad = null;
		}
	}

	// Load the window around absolute row `absRow` when it is outside the loaded rows or
	// within a page of an edge with more rows beyond. Returns the row's window position,
	// clamped to the loaded rows.
	async function windowIndexOf(absRow: number): Promise<number> {
		while (windowLoad) await windowLoad;
		const target = Math.max(0, Math.min(absRow, Math.max(total, displayRecords.length) - 1));
		const perPage = rowsPerPage();
		if (onwindow && needsShift(target - windowOffset, perPage, records.length, windowOffset, total) && !hasUncommittedNewRow()) {
			if (editableActive) cleanupEmptyNewRows();
			await loadWindow({ offset: windowOffsetFor(target, perPage, total), limit: windowSize(perPage) });
			if (editableActive) editableRecords = toEditableRecords();
		}
		return Math.max(0, Math.min(target - windowOffset, displayRecords.length - 1));
	}

	// Mouse wheel / scrollbar (navigation mode): near the top or bottom of the loaded
	// window, load the window around the rows in view and keep them in place
	// ("loading more"). Keyboard moves load windows through windowIndexOf.
	let scrollTimer: ReturnType<typeof setTimeout> | undefined;
	function handleTableScroll(event: Event) {
		if (!onwindow || !isNavigation) return;
		const container = event.currentTarget as HTMLElement;
		clearTimeout(scrollTimer);
		scrollTimer = setTimeout(() => shiftWindowForScroll(container), 80);
	}

	async function shiftWindowForScroll(container: HTMLElement) {
		const row = tableBodyElement?.querySelector('tr') as HTMLElement | null;
		if (!onwindow || windowLoad || pendingTarget !== null || !row || row.offsetHeight === 0) return;
		const rowHeight = row.offsetHeight;
		const perPage = rowsPerPage();
		const firstVisible = Math.floor(container.scrollTop / rowHeight);
		const nearTop = windowOffset > 0 && firstVisible < perPage;
		const nearBottom = moreBelow && firstVisible + perPage >= records.length - perPage;
		if (!nearTop && !nearBottom) return;

		const absFirst = windowOffset + firstVisible;
		const newOffset = windowOffsetFor(absFirst, perPage, total);
		if (newOffset === windowOffset) return;
		const absSelected = windowOffset + selectedIndex;
		const withinRow = container.scrollTop - firstVisible * rowHeight;

		await loadWindow({ offset: newOffset, limit: windowSize(perPage) });
		container.scrollTop = (absFirst - windowOffset) * rowHeight + withinRow;
		// Keep the selected record selected if it is still loaded; don't scroll to it
		const index = Math.max(0, Math.min(absSelected - windowOffset, displayRecords.length - 1));
		if (index !== selectedIndex) {
			skipAutoScroll = true;
			selectedIndex = index;
		}
	}

	// Search box: runs on the server over all records, shortly after the user stops typing
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	function handleSearchInput() {
		clearTimeout(searchTimer);
		searchTimer = setTimeout(() => applySearchAndSort({ search: searchQuery }), 300);
	}

	// New search or sort: leave cell editing (the cell is saved, as when focus leaves the
	// table), then load the first window of the new result
	async function applySearchAndSort(request: ListWindowRequest) {
		if (!onwindow) return;
		if (editableActive && !isNavigation && currentCellRow >= 0) {
			const record = displayRecords[currentCellRow];
			const field = visibleColumns()[currentCellCol];
			if (record) await handleCellBlur(record, currentCellRow, field?.source, true);
		}
		if (editableActive) exitToNavigation(false); // keep the focus in the search box
		await onwindow({ ...request, offset: 0, limit: windowSize(rowsPerPage()) });
		selectedIndex = records.length > 0 ? 0 : -1;
	}

	// Track list page element for focus
	let listPageElement: HTMLDivElement | null = null;

	// Auto-focus the page on mount and when records load (but not when modal is open)
	$effect(() => {
		if (listPageElement && isNavigation && records.length > 0 && !modalOpen) {
			setTimeout(() => {
				// Only when nothing else has the focus: never take it from a cell, the search
				// box or another control the user moved to
				const active = document.activeElement;
				// Opened from a codeunit (RunModal): the modal around it has the focus first
				const unfocused =
					!active || active === document.body || (pickOnEnter && !listPageElement?.contains(active));
				// A subpage never takes the focus from its card
				if (isNavigation && !modalOpen && unfocused && !subpage) listPageElement?.focus();
			}, 100);
		}
	});

	// Window-level keyboard shortcuts (to capture before browser handles them)
	$effect(() => {
		function handleGlobalKeydown(event: KeyboardEvent) {
			// Skip if a modal or the Switch Company dialog (Ctrl+O) is open, or the column
			// header menu (it handles its own keys, Esc closes it)
			// … or a codeunit's message box / a page it opened (they handle Esc themselves), or any
			// other modal — unless this list is inside the top one (a page opened with RunModal, a
			// page frame)
			if (modalOpen || get(companySwitchOpen) || columnMenu || progressModalOpen || dialogOpen || runPage) return;
			if (isModalOpen() && !isInTopModal(listPageElement)) return;
			// The keys of an action menu (and other parts marking their keys as their own) are
			// theirs — the filter pane's Esc is handled just below
			// (only those inside this list: a card's subpage wrapper is around the list, its keys
			// are the list's)
			// An open action menu floats on <body>, outside the list, and its keys are its own too
			if ((event.target as Element | null)?.closest?.('[data-action-menu]')) return;
			// … and so are the Zoom panel's (it sits beside every page)
			if ((event.target as Element | null)?.closest?.('[data-zoom-panel]')) return;
			const ownKeys = (event.target as Element | null)?.closest?.('[data-own-keys]');
			if (ownKeys && listPageElement?.contains(ownKeys) && !ownKeys.closest('.filter-pane')) return;
			// A subpage's shortcuts only while the cursor is in it (the card has its own)
			if (subpage && !listPageElement?.contains(document.activeElement)) return;

			// Esc in the filter pane closes the pane (not the list) and returns to the list
			if (event.key === 'Escape' && event.target instanceof Element && event.target.closest('.filter-pane')) {
				event.preventDefault();
				event.stopPropagation();
				handleCloseFilterPane();
				listPageElement?.focus();
				return;
			}

			// Handle Escape specially - works even in input fields (behavior)
			if (event.key === 'Escape') {
				event.preventDefault();
				event.stopPropagation();
				if (isCellEditing) {
					// Revert edit, back to cell-selected
					exitEditingToCellSelected(true);
				} else if (isCellSelected) {
					// Back to navigation mode — in a card's lines straight back to the card's
					// fields (the next Esc closes the card)
					exitToNavigation(!subpage);
					if (subpage) closeList();
				} else if (multiSelected) {
					// Several rows selected: back to the cursor row
					clearSelection();
				} else {
					closeList();
				}
				return;
			}

			const shortcutKey = getShortcutKey(event);

			// Ctrl+F7 (Table Filter): show/hide the filter pane — also from a filter field
			if (shortcutKey === commonShortcuts.FILTER) {
				event.preventDefault();
				event.stopPropagation();
				handleToggleFilters();
				if (!filterPaneOpen) listPageElement?.focus();
				return;
			}

			// Skip other shortcuts if we're in an input field (but not cell-editing inputs in the table)
			if (event.target instanceof HTMLInputElement || event.target instanceof HTMLTextAreaElement || event.target instanceof HTMLSelectElement) {
				// … except an action's shortcut in a header field above the list, where the cursor
				// starts on a journal. A value typed there is not applied yet, and the action would
				// run on the batch still shown: leaving the field applies it (the page opens again),
				// and the user presses the key again on what is then shown
				const header = headerFieldInput(event.target);
				const headerAction = header ? allActions().find(a => a.shortcut && normalizeShortcut(a.shortcut) === shortcutKey) : undefined;
				if (header && headerAction) {
					event.preventDefault();
					event.stopPropagation();
					if (headerValueTyped(header)) header.blur();
					else handleAction(headerAction.name);
				}
				return;
			}

			// Ctrl+C in navigation mode: the cursor cell's value, or the rows (the row selector,
			// several rows selected) — here, not in the list's own shortcuts, so they also work
			// when the list has no focus. Selected text is left to the browser.
			if (isNavigation && shortcutKey === 'Ctrl+C') {
				if (String(window.getSelection() ?? '').trim() !== '') return;
				event.preventDefault();
				event.stopPropagation();
				void handleCopy();
				return;
			}
			// Ctrl+V: paste copied records (lists that allow it; also into an empty list)
			if (page.page.copy_paste_allowed && isNavigation && shortcutKey === 'Ctrl+V') {
				event.preventDefault();
				event.stopPropagation();
				handlePasteRecords();
				return;
			}

			// Check if this matches any action shortcut (normalize the action shortcut for comparison)
			const action = allActions().find(a => a.shortcut && normalizeShortcut(a.shortcut) === shortcutKey);
			if (action) {
				event.preventDefault();
				event.stopPropagation();
				handleAction(action.name);
			}
		}

		window.addEventListener('keydown', handleGlobalKeydown, true); // capture phase
		return () => window.removeEventListener('keydown', handleGlobalKeydown, true);
	});

	// Note: Focus is handled explicitly in transition functions, handleCellKeyDown(), and insertNewRow()
	// No auto-focus effect needed - it interferes with user clicks

	// Load customizations (the browser's copy of the user's layout; again when it came from the server)
	$effect(() => {
		void $layoutVersion;
		const userId = $currentUser?.user_id || 'anonymous';
		columnCustomizations = loadPageCustomizations<Record<string, ItemCustomization>>(
			userId,
			page.page.id
		);
		columnWidths = loadColumnWidths(userId, page.page.id);
		showRowNumbers = loadRowNumbersPreference(userId, page.page.id);
	});

	// Track selected row index
	let selectedIndex = $state(-1);

	// Multi-row selection: Ctrl/Shift+click, Shift+arrows, Ctrl+A — in navigation mode
	// only. Records by key (never by row position: windows, search and sort move rows). With
	// one record or none selected the list behaves as before: actions use the cursor row.
	let selection = $state<ListSelection>(emptySelection());
	const multiSelected = $derived(isMultiSelection(selection, total));
	const selectedCount = $derived(selectionCount(selection, total));
	// All keys of the list in its order, for Shift ranges past the loaded window
	let allKeysCache: { query: string; keys: string[] } | null = null;

	// Track table body element for scrolling
	let tableBodyElement: HTMLElement | null = null;

	// Auto-select first row when records load
	$effect(() => {
		if (records.length > 0 && selectedIndex === -1) {
			selectedIndex = 0;
		}
	});

	// Esc / close in navigation mode: back to the page this list was opened from (drilldown,
	// card action — Esc closes the page), otherwise to the main menu
	function closeList() {
		if (onclose) {
			onclose();
		} else {
			pageNav.close(returnUrl ?? '/');
		}
	}

	// Select the record the list was opened for (returning from a drilldown), once
	let initialSelectDone = false;
	$effect(() => {
		if (initialSelectDone || !initialSelectKey || records.length === 0) return;
		initialSelectDone = true;
		const index = records.findIndex((r) => getRecordId(r, primaryKeyField, primaryKeyFieldsList) === initialSelectKey);
		if (index >= 0) selectedIndex = index;
		// Back from a page a modal card opened (Statistics, Comments …): the card again, on
		// the record — the parameter leaves the URL, so closing the card stays on the list
		if (index >= 0 && initialOpenCard && page.page.modal_card && !subpage) {
			const url = pageNav.location();
			url.searchParams.delete('card');
			pageNav.replaceState(url.pathname + url.search);
			const record = records[index];
			setTimeout(() => openModalCard(record), 0);
		}
	});

	// Opened from a lookup's New (?new=1): start a new record ready to type, once — the
	// parameter leaves the URL, so a reload does not start another
	let startNewDone = false;
	$effect(() => {
		if (startNewDone || !startNew || subpage) return;
		startNewDone = true;
		const url = pageNav.location();
		url.searchParams.delete('new');
		pageNav.replaceState(url.pathname + url.search);
		setTimeout(() => handleAction('New'), 0);
	});

	// Keep the selection on a loaded row when the window gets shorter (search, delete)
	$effect(() => {
		if (selectedIndex >= displayRecords.length) {
			selectedIndex = displayRecords.length > 0 ? displayRecords.length - 1 : -1;
		}
	});

	// Auto-scroll selected row into view (not after a window shift caused by the user
	// scrolling: that would scroll the list back to the selection)
	let skipAutoScroll = false;
	$effect(() => {
		if (selectedIndex >= 0 && tableBodyElement) {
			if (skipAutoScroll) {
				skipAutoScroll = false;
				return;
			}
			scrollRowIntoView(selectedIndex);
		}
	});

	// Scroll the list so the given displayed row is fully visible. The column header is
	// sticky, so the browser's scrollIntoView would park a row moving up *behind* the header
	// (e.g. the first record after PageUp); scroll the list container ourselves instead,
	// keeping rows below the header.
	function scrollRowIntoView(rowIndex: number) {
		const row = tableBodyElement?.querySelectorAll('tr')[rowIndex] as HTMLElement | undefined;
		if (!row) return;
		const container = row.closest('.table-container') as HTMLElement | null;
		if (!container) {
			row.scrollIntoView({ block: 'nearest' });
			return;
		}
		const headerHeight = (container.querySelector('thead') as HTMLElement | null)?.offsetHeight ?? 0;
		const box = container.getBoundingClientRect();
		const rowBox = row.getBoundingClientRect();
		const visibleTop = box.top + headerHeight;
		const visibleBottom = box.top + container.clientHeight; // excludes horizontal scrollbar
		if (rowBox.top < visibleTop) {
			container.scrollTop -= visibleTop - rowBox.top;
		} else if (rowBox.bottom > visibleBottom) {
			container.scrollTop += rowBox.bottom - visibleBottom;
		}
	}

	// Edit List mode state (full list editing)
	let currentCellRow = $state<number>(-1);
	let currentCellCol = $state<number>(-1);

	// Modal card state
	let modalOpen = $state(false);
	let modalCardPage = $state<PageDefinition | null>(null);
	let modalRecord = $state<Record<string, any>>({});
	let modalOriginalRecord = $state<Record<string, any>>({}); // Track original for change detection
	let modalIsNewRecord = $state(false);
	let modalCaptions = $state<Record<string, string>>({});
	let modalFieldTypes = $state<Record<string, string>>({}); // Field type metadata for modal card
	let modalOptions = $state<Record<string, Record<string, string>>>({}); // Option field values
	let modalLookups = $state<Record<string, LookupData>>({}); // Table relation lookup values
	let modalOptionsLoaded = $state(false); // Track if options have been loaded (prevent re-render during editing)
	let modalSaving = $state(false);
	let skipNextAutoSave = $state(false);
	let lastSaveToastTime = 0; // Debounce for save toast
	let modalHadChanges = $state(false); // Track if modal made any changes
	let modalInitialEditMode = $state(false); // Start modal in edit mode
	let modalRecordDeleted = $state(false); // Prevent saves after delete
	let modalSaveBlocked = $state(false); // Block editing due to save error
	let modalSaveBlockedMessage = $state(''); // Error message for blocked state

	// Get selected record. selectedIndex indexes the rows as displayed (after search and
	// column sort), so look the row up in displayRecords — never records[selectedIndex], which
	// is a different record whenever the list is searched or sorted. While cells are being
	// edited the displayed rows are editable copies: return the saved record with the same
	// persisted key. An uncommitted new row has no saved record, so it is no selection.
	const selectedRecord = $derived(
		findSelectedRecord(displayRecords, selectedIndex, records, editableActive, primaryKeyField, primaryKeyFieldsList)
	);

	// Zoom (Ctrl+F8): the cursor row's record, with the list's FlowFilters. Rows of a temporary
	// page or a posting preview are not in the database: nothing to show
	const zoomTarget = $derived.by<ZoomTarget | null>(() => {
		if (!selectedRecord || page.page.source_table_temporary || pageParams.preview) return null;
		const key = getRecordId(selectedRecord, primaryKeyField, primaryKeyFieldsList);
		if (key === undefined || key === null) return null;
		return {
			table: page.page.source_table,
			key,
			flowFilters: apiFlowFilters(currentFlowFilters, page.page.flow_filter_fields, locale),
			version: selectedRecord
		};
	});
	onMount(() => zoom.register(() => listPageElement, () => zoomTarget));

	// Report the cursor's record (RunModal lookup: OK picks it)
	$effect(() => {
		oncurrent?.(selectedRecord ?? undefined);
	});

	// Handle running a codeunit
	// The backend decides whether to use progress based on codeunit.UsesProgress()
	async function handleRunObject(runObject: string) {
		let codeunitId: number;
		let isReport = false; // "report:ID": a processing-only report (request page, then the report)
		// "<type>:<object>.<function>": a registered function called with the current record
		const isFunction = /^[a-z]+:[^.(]+\.[A-Za-z_]\w*(\(.*\))?$/.test(runObject) && !runObject.startsWith('field:');
		if (isFunction && !selectedRecord) {
			toast.error(t(ERR.NO_RECORD_SELECTED));
			return;
		}

		// Check if it's a field reference (format: "field:fieldname")
		if (runObject.startsWith('field:')) {
			const fieldName = runObject.substring(6); // Remove "field:" prefix
			if (!selectedRecord) {
				toast.error(t(ERR.NO_RECORD_SELECTED));
				return;
			}
			const fieldValue = selectedRecord[fieldName];
			if (fieldValue === undefined || fieldValue === null || fieldValue === 0) {
				toast.error(`No codeunit specified in ${fieldName}`);
				return;
			}
			codeunitId = typeof fieldValue === 'number' ? fieldValue : parseInt(String(fieldValue), 10);
		} else if (isFunction) {
			codeunitId = 1; // not used: the function is named
		} else {
			// Parse the run_object string (format: "codeunit:ID")
			const [objectType, objectId] = runObject.split(':');
			isReport = objectType === 'report';
			if (objectType !== 'codeunit' && !isReport) {
				toast.error(t(ERR.UNKNOWN_OBJECT_TYPE, objectType));
				return;
			}
			codeunitId = parseInt(objectId, 10);
		}

		if (isNaN(codeunitId) || codeunitId <= 0) {
			toast.error(t(ERR.INVALID_CODEUNIT_ID));
			return;
		}

		// Show progress modal initially - backend decides if it's actually used
		progressModalOpen = true;
		progressTitle = t(MSG.PROCESSING);
		progressValue = 0;
		progressMessage = '';
		progressError = '';
		progressErrorDetails = null;
		progressConfirmMode = false;
		progressConfirmMessage = '';
		confirmResponseCallback = undefined;
		progressInputMode = false;
		progressInputFields = [];
		inputResponseCallback = undefined;

		try {
			// Several records selected: the codeunit gets them (rec.SetSelectionFilter)
			const jobSelection = selection.all
				? { all: true, query: selectionQuery() }
				: multiSelected
					? { keys: [...selection.keys] }
					: undefined;
			const result = await startJob(codeunitId, selectedRecord || {}, {
				onProgress: (event) => {
					// When receiving progress, exit confirm/input mode
					progressConfirmMode = false;
					progressInputMode = false;
					progressValue = event.value;
					if (event.message) {
						progressMessage = event.message;
					}
				},
				onComplete: (event) => {
					progressConfirmMode = false;
					progressInputMode = false;
					progressValue = 100;
					if (event.message) {
						progressMessage = event.message;
					}
				},
				onError: (err, details) => {
					progressConfirmMode = false;
					progressInputMode = false;
					progressError = err;
					progressErrorDetails = details ?? null;
				},
				onConfirm: (event, respond) => {
					// Show confirm dialog
					progressConfirmMode = true;
					progressConfirmMessage = event.message;
					confirmResponseCallback = (response: boolean) => {
						// Reset confirm mode before sending response
						progressConfirmMode = false;
						progressConfirmMessage = '';
						respond(response);
					};
				},
				onRunPage: (event, respond) => {
					const data = event.data ?? {};
					runPage = {
						pageId: Number(data.page_id),
						filters: (data.filters as import('#lib/types/api.js').TableFilter[]) ?? [],
						select: (data.select as string) || undefined,
						lookupMode: data.lookup_mode === true,
						flowFilters: (data.flow_filters as import('#lib/types/api.js').TableFilter[]) ?? [],
						fixedFilters: (data.fixed_filters as import('#lib/types/api.js').FixedFilter[]) ?? [],
						params: (data.params as Record<string, string>) ?? undefined,
						respond
					};
				},
				onInputRequest: (event, respond) => {
					// Show input dialog
					progressInputMode = true;
					progressInputFields = (event.data?.fields as typeof progressInputFields) || [];
					progressInputDataItems = (event.data?.data_items as RequestDataItem[]) || [];
					progressOptionsCaption = (event.data?.options_caption as string) || '';
					progressPrinted = event.data?.printed === true;
					progressDefaultOutput = (event.data?.default_output as string) || 'preview';
					if (event.message) progressTitle = event.message;
					inputResponseCallback = (values: Record<string, string> | null) => {
						progressInputMode = false;
						progressInputFields = [];
						respond(values);
					};
				},
				onSyncResult: (syncResult) => {
					// Sync result - close progress modal immediately and show dialog/toast
					progressModalOpen = false;
					// The function asked the page to reload (e.g. it changed the lines)
					if (syncResult.refresh) onaction?.('Refresh');
					markRecords(syncResult.data?.mark);
					if (syncResult.success) {
						// the page the result opens (a line's Reservation page), after its message box
						pendingOpen = openPagePath(syncResult.data?.open_page);
						if (syncResult.dialog) {
							dialogData = syncResult.dialog;
							dialogOpen = true;
						} else if (!pendingOpen) {
							toast.success(syncResult.message || t(MSG.CODEUNIT_SUCCESS));
						}
						if (!dialogOpen) openPending();
					} else {
						// an error stays in the dialog until the user closes it (Close or Esc)
						progressError = syncResult.message || t(ERR.CODEUNIT_FAILED);
						progressModalOpen = true;
					}
				}
			}, jobSelection, isFunction ? 'function' : isReport ? 'report' : 'codeunit', isFunction ? runObject : undefined, {
				filters: cardNavigationQuery?.filters,
				fixed_filters: cardNavigationQuery?.fixed_filters,
				page_params: pageParams,
				page_id: page.page.id
			});

			// For async jobs, keep modal open briefly to show 100%
			if (result && 'job_id' in result) {
				await new Promise((resolve) => setTimeout(resolve, 500));
				progressModalOpen = false;
				// The codeunit's closing message box (Message), else a plain notice
				const finalDialog = (result as { data?: Record<string, unknown> }).data?.dialog as DialogResult | undefined;
				// the page the result opens afterwards (the order a quote became), after its message
				pendingOpen = progressError ? null : openPagePath((result as { data?: Record<string, unknown> }).data?.open_page);
				if (!progressError && finalDialog) {
					dialogData = finalDialog;
					dialogOpen = true;
				} else if (!progressError && !printoutOf((result as { data?: Record<string, unknown> }).data)) {
					// the result's message (a function without progress that asked or opened a page)
					toast.success((result as { message?: string }).message || t(MSG.JOB_COMPLETED));
				}
				if (!dialogOpen) openPending();
				// Refresh list data to reflect changes (e.g. new entries, status updates)
				onaction?.('Refresh');
				markRecords((result as { data?: Record<string, unknown> }).data?.mark);
			}
		} catch (err) {
			// every error stays in the dialog until the user closes it (Close or Esc) — a long job
			// may fail while nobody watches; one with details has Show Entries too
			if (!progressError) progressError = err instanceof Error ? err.message : t(ERR.CODEUNIT_FAILED);
			progressModalOpen = true;
		}
	}

	// The footer shows the calculated fields of the cursor row (selected row, or the row of the
	// selected/edited cell)
	function footerRecord(): Record<string, any> | undefined {
		const row = isNavigation ? selectedIndex : currentCellRow;
		return row >= 0 ? displayRecords[row] : undefined;
	}
	function formatFooterValue(value: any, field: Field): string {
		if (value === undefined || value === null) return '';
		if (isDateType(fieldTypes[field.source])) return formatDate(String(value), locale);
		if (typeof value === 'number' || (typeof value === 'string' && field.decimal_places)) return formatDecimal(value, field.decimal_places);
		return String(value);
	}

	// A footer value printed as an amount (IBM Plex Mono): a decimal, as formatFooterValue shows it
	function footerIsAmount(value: any, field: Field): boolean {
		if (value === undefined || value === null || isDateType(fieldTypes[field.source])) return false;
		return typeof value === 'number' || (typeof value === 'string' && !!field.decimal_places);
	}

	// A saved row comes back with the page's calculated fields (the footer follows the edit)
	function rowPageId(): number | undefined {
		return page.page.has_record_triggers ? page.page.id : undefined;
	}

	// The page's actions with the items of its menu buttons (one list for names and shortcuts)
	function allActions(): Action[] {
		const flat = (actions: Action[] | undefined): Action[] =>
			(actions ?? []).flatMap((a) => [a, ...flat(a.items)]);
		return flat(page.page.actions);
	}

	// A menu item: run what it runs (an item without run_object / run_page does nothing)
	async function handleMenuItem(item: Action) {
		if (item.run_object || item.run_page || item.run_page_field) await handleAction(item.name);
	}

	// Whether an action button can run now (the action bar, the Actions menu, the row menu)
	function actionDisabled(action: Action): boolean {
		// an action the user may not run (denied by the server)
		if (action.enabled === false) return true;
		// New and Refresh are always enabled
		if (action.name === 'New' || action.name === 'Refresh') return false;

		// Edit opens the card (a list with a card page: needs a row), or edits the
		// lines of an editable list
		if (action.name === 'Edit') return page.page.card_page_id ? !selectedRecord : page.page.editable !== true;

		// Delete requires a selected record (or several selected rows)
		if (action.name === 'Delete') return !selectedRecord && !multiSelected;

		// A codeunit or report runs on the list's filters: no row needed (an empty
		// journal can be calculated or posted)
		if (runsOnListFilters(action.run_object)) return false;

		// Searching again with the header fields needs no row (Navigate's Find)
		if (action.apply_header_fields) return false;

		// Other buttons require selection
		return !selectedRecord;
	}

	// Whether a menu button's item can run: when it runs something, it needs a record unless it
	// runs on the list's filters
	function menuItemDisabled(item: Action): boolean {
		if (item.enabled === false) return true;
		return !!(item.run_object || item.run_page || item.run_page_field || item.file_url) && !runsOnListFilters(item.run_object) && !selectedRecord;
	}

	// The page's own actions (top level): buttons; their menu buttons' items are menu items
	const topLevelActions = $derived(new Set(page.page.actions ?? []));

	// An entry of the Actions menu or the row menu: a button's action or a menu button's item
	function entryDisabled(item: Action): boolean {
		return topLevelActions.has(item) ? actionDisabled(item) : menuItemDisabled(item);
	}

	async function runEntry(item: Action) {
		if (topLevelActions.has(item)) await handleAction(item.name);
		else await handleMenuItem(item);
	}

	// Actions that are not promoted have no button: the Actions menu holds them
	const moreActions = $derived<Action | null>(
		(() => {
			const hidden = (page.page.actions ?? []).filter((a) => !a.promoted);
			return hidden.length > 0 ? { name: '__more_actions', caption: t(LIST.MORE_ACTIONS), image: 'Run', items: hidden } : null;
		})()
	);

	// ---- Export to Excel / CSV (Alt+Shift+X; the row menu too) ----
	// The list as shown — its visible columns in the user's order, the selected rows or the whole
	// list's query — written by the server (POST /api/tables/:table/export) and downloaded
	const EXPORT_MENU = '__export';
	const EXPORT_KEY = 'Alt+Shift+X';
	let exporting = $state(false);
	const exportMenu = $derived<Action>({
		name: EXPORT_MENU,
		caption: exporting ? t(LIST.EXPORTING) : t(LIST.EXPORT),
		image: 'Export',
		items: [
			{ name: '__export_xlsx', caption: t(LIST.EXPORT_XLSX), image: 'Export' },
			{ name: '__export_csv', caption: t(LIST.EXPORT_CSV), image: 'Export' }
		]
	});
	// X opens it (Alt+Shift+X), underlined where the caption has an X
	const exportMnemonic = $derived({ letter: 'X', index: Array.from(exportMenu.caption).findIndex((c) => c.toUpperCase() === 'X') });

	function isExportItem(item: Action): boolean {
		return item.name === '__export_xlsx' || item.name === '__export_csv';
	}

	async function exportList(format: ExportFormat) {
		if (exporting) return;
		const cols = visibleColumns();
		if (cols.length === 0) return;
		exporting = true;
		try {
			const { blob, filename } = await api.exportRecords(
				page.page.source_table,
				{
					format,
					columns: cols.map((f) => ({ field: f.source, caption: getFieldCaption(f.source, captions, f.caption), width: Math.round(getColumnWidth(f)) })),
					file_name: page.page.caption,
					...exportSelection(selection, multiSelected)
				},
				{ ...selectionQuery(), page_id: page.page.id, page_params: pageParams }
			);
			downloadBlob(blob, filename);
		} catch (err) {
			toast.error(err instanceof Error ? err.message : String(err));
		} finally {
			exporting = false;
		}
	}

	function runExportItem(item: Action) {
		void exportList(item.name === '__export_csv' ? 'csv' : 'xlsx');
	}

	// The action bar's menu buttons (then the Actions menu) and their underlined letters:
	// Alt+Shift+letter opens one (utils/mnemonics.ts); a letter an action's key uses is left out
	const barMenus = $derived<Action[]>([
		...(page?.page?.actions ?? []).filter((a) => a.promoted && a.items?.length),
		...(moreActions ? [moreActions] : [])
	]);
	const menuLetters = $derived(
		assignMnemonics(
			barMenus.map((m) => m.caption),
			takenMenuLetters([...allActions().map((a) => a.shortcut), EXPORT_KEY])
		)
	);
	const menuRefs: Record<string, { openMenu: () => void } | undefined> = $state({});
	function menuLetter(action: Action) {
		return menuLetters[barMenus.indexOf(action)] ?? null;
	}

	// ---- The row menu (right-click on a row, Shift+F10, the context menu key) ----
	// Every action of the page, as on the action bar (menu buttons as sub-menus), for the
	// cursor row; Delete deletes the selected rows. A right-click on a row outside the selection
	// selects that row first. Navigation mode only: in a cell the browser's menu (copy, paste).
	let rowMenu = $state<{ x: number; y: number } | null>(null);

	// Zoom in the row menu (Ctrl+F8 anywhere): opens the side panel on the cursor row
	const ZOOM_ENTRY = '__zoom';
	const zoomEntry = $derived<MenuEntry>({ name: ZOOM_ENTRY, caption: t(ZOOM.SHOW), image: 'Info', shortcut: ZOOM_KEY });

	const rowMenuEntries = $derived<MenuEntry[]>(
		(page.page.actions ?? []).map((action, i) => {
			const previous = (page.page.actions ?? [])[i - 1];
			const isRecordAction = ['New', 'Edit', 'Delete'].includes(action.name);
			const entry: MenuEntry = { ...action };
			// a line between the record's own actions and the page's functions
			if (i > 0 && !isRecordAction && previous && ['New', 'Edit', 'Delete'].includes(previous.name)) entry.separator = true;
			if (action.name === 'Delete' && multiSelected) entry.note = `(${selectedCount})`;
			return entry;
		}).concat([{ ...exportMenu, separator: (page.page.actions ?? []).length > 0 }, zoomEntry])
	);

	// The row menu's entries are copies: find the page's action again by its name
	function rowMenuAction(item: Action): Action {
		return (page.page.actions ?? []).find((a) => a.name === item.name && !item.items === !a.items) ?? item;
	}

	function rowMenuDisabled(item: Action): boolean {
		if (item.name === ZOOM_ENTRY) return false;
		if (isExportItem(item)) return exporting;
		const action = rowMenuAction(item);
		return topLevelActions.has(action) ? actionDisabled(action) : menuItemDisabled(item);
	}

	async function runRowMenuEntry(item: Action) {
		if (item.name === ZOOM_ENTRY) return zoom.setOpen(true);
		if (isExportItem(item)) return runExportItem(item);
		const action = rowMenuAction(item);
		if (topLevelActions.has(action)) await handleAction(action.name);
		else await handleMenuItem(item);
	}

	function handleRowContextMenu(index: number, event: MouseEvent) {
		if (!isNavigation || rowMenuEntries.length === 0) return;
		event.preventDefault();
		const record = displayRecords[index];
		if (!record) return;
		// A row outside the selection: it becomes the selection (and the cursor row)
		if (!(multiSelected && isSelected(selection, rowKey(record)))) {
			clearSelection();
			const cell = (event.target as HTMLElement | null)?.closest('td');
			const col = cell?.dataset.cursorCol;
			if (col !== undefined && col !== '') cursorCol = Number(col);
			selectedIndex = index;
		}
		rowMenu = { x: event.clientX, y: event.clientY };
	}

	// Shift+F10 / the context menu key: the menu at the cursor row
	function openRowMenuAtCursor() {
		if (selectedIndex < 0 || rowMenuEntries.length === 0) return;
		const row = tableBodyElement?.querySelector<HTMLElement>(`tr[data-row-index="${selectedIndex}"]`);
		const box = row?.getBoundingClientRect();
		if (!box) return;
		rowMenu = { x: box.left + 24, y: box.bottom };
	}

	function closeRowMenu(refocus: boolean) {
		rowMenu = null;
		if (refocus) listPageElement?.focus({ preventScroll: true });
	}

	// Handle action clicks
	// A codeunit or report action runs on the list's filters, also without a row (classic
	// RUN(…, Rec) with the form's filters) — a table function needs the row
	function runsOnListFilters(runObject: string | undefined): boolean {
		return !!runObject && (runObject.startsWith('codeunit:') || runObject.startsWith('report:'));
	}

	async function handleAction(actionName: string) {
		// Several rows selected: Delete deletes them all (other actions use the cursor row)
		if (actionName === 'Delete' && multiSelected && isNavigation) {
			handleBulkDelete();
			return;
		}

		// Check if the action has a run_object
		const action = allActions().find(a => a.name === actionName);
		if (action?.run_object) {
			await handleRunObject(action.run_object);
			return;
		}
		// file_url: the selected row's file from the server, saved or shown over the list
		if (action?.file_url) {
			const path = fileActionPath(action.file_url, selectedRecord);
			if (path) await openFile(path, !!action.file_preview);
			return;
		}
		// run_page: open the page, filtered to the selected row when the action names a filter
		// (run_page_filter_field = row[run_page_filter_value]); Esc there comes back to this row.
		// run_page_field: the page in the row's field (a Navigate line's entries)
		if (action?.run_page || action?.run_page_field) {
			const row = selectedRecord;
			const url = runPagePath(action, row);
			if (!url) return; // no row to filter on
			pageNav.open(withReturn(url, row ? getRecordId(row, primaryKeyField, primaryKeyFieldsList) : undefined));
			return;
		}

		// Handle Edit action - open card page in edit mode
		if (actionName === 'Edit') {
			if (page.page.card_page_id && selectedRecord) {
				if (page.page.modal_card) {
					// Open as modal card in edit mode
					await openModalCard(selectedRecord, true);
				} else {
					// Navigate to card page
					onaction?.(actionName, selectedRecord);
				}
				return;
			} else if (page.page.editable) {
				// Toggle inline edit mode
				if (isNavigation) {
					if (selectedIndex >= 0) enterCellSelected(selectedIndex, editColumn());
				} else {
					exitToNavigation();
				}
				return;
			}
		}

		// Handle "New" action - prioritize opening card page if available
		if (actionName === 'New') {
			if (page.page.card_page_id) {
				if (page.page.modal_card) {
					// Open as modal card
					await openModalCard({ ...newRowValues }); // the filters' and a subpage's link values
				} else {
					// Navigate to card page
					onaction?.(actionName, undefined);
				}
				return;
			} else if (page.page.editable) {
				// Inline editing (no card page available)
				handleNew();
				return;
			}
		}

		// Handle Delete action
		if (actionName === 'Delete') {
			if (page.page.editable) {
				handleDelete();
				return;
			}
		}

		onaction?.(actionName, selectedRecord || undefined);
	}

	// Editable copy of the records. _key holds each record's persisted primary key, so a
	// record whose key field the user edits is still addressed by its stored key
	// _saved holds the values last saved, so a row the user did not change is never written.
	function toEditableRecords(): Array<Record<string, any>> {
		return records.map(r => ({ ...r, _key: getRecordId(r, primaryKeyField, primaryKeyFieldsList), _saved: deepCopy(r) }));
	}

	// Ctrl+Insert (new line) or Alt+N (New) inserts a new row. Not Ctrl+N: browsers
	// reserve it for a new window and never pass it to the page.
	function isNewRowShortcut(event: KeyboardEvent): boolean {
		const shortcutKey = getShortcutKey(event);
		return shortcutKey === 'Ctrl+Insert' || shortcutKey === commonShortcuts.NEW;
	}

	// Row index convention: every row index in the editing code (currentCellRow, selectedIndex,
	// rowIndex, prevRow, ...) is a position in displayRecords — the rows as shown, after search
	// and column sort. editableRecords holds the same row objects in their underlying order:
	// insert and remove rows there by identity, never by a displayed index, then map back with
	// displayIndexOf().
	function displayIndexOf(row: Record<string, any>): number {
		return displayRecords.findIndex((r) => r === row || (!!row._tempId && r._tempId === row._tempId));
	}

	// Insert a row into editableRecords right after the given displayed row (at the end if
	// there is none) and return its displayed index
	function insertRowAfter(newRow: Record<string, any>, anchor: Record<string, any> | undefined): number {
		const anchorPos = anchor ? editableRecords.indexOf(anchor) : -1;
		const insertPos = anchorPos >= 0 ? anchorPos + 1 : editableRecords.length;
		editableRecords = [...editableRecords.slice(0, insertPos), newRow, ...editableRecords.slice(insertPos)];
		return displayIndexOf(newRow);
	}

	// Handle new record - insert blank row below current selection
	function handleNew() {
		if (page.page.posted) return; // posted entries come from posting only
		// Initialize editable records if not already active
		if (!editableActive) {
			editableRecords = toEditableRecords();
			editableActive = true;
		}

		// If an empty new row already exists, just focus it instead of creating another
		const existingNewRowIndex = displayRecords.findIndex(r => isEmptyNewRecord(r));
		if (existingNewRowIndex >= 0) {
			selectedIndex = existingNewRowIndex;
			currentCellRow = existingNewRowIndex;
			currentCellCol = 0;
			cellState = 'cell-selected';
			focusCellSelectedElement(currentCellRow, currentCellCol);
			return;
		}

		// Inserted below the currently selected row (or at the end if none is selected)
		const anchor = selectedIndex >= 0 ? displayRecords[selectedIndex] : displayRecords[displayRecords.length - 1];
		const newRecord = createNewRecord(anchor, true);
		const insertIndex = insertRowAfter(newRecord, selectedIndex >= 0 ? displayRecords[selectedIndex] : undefined);

		// Update selection to the new row
		selectedIndex = insertIndex;

		// Focus the first cell of the new row in cell-selected mode
		currentCellRow = insertIndex;
		currentCellCol = 0;
		cellState = 'cell-selected';
		focusCellSelectedElement(currentCellRow, currentCellCol);
	}

	// The cursor into the lines (Tab from a journal's header fields): the first column of the
	// first line, cell-selected — an empty journal starts a new line
	export function enterLines() {
		if (!page.page.editable) {
			if (displayRecords.length > 0) selectedIndex = 0;
			listPageElement?.focus();
			return;
		}
		if (displayRecords.length > 0) {
			enterCellSelected(0, 0);
		} else {
			handleNew();
		}
	}

	// --- 3-State Transition Functions ---

	// Enter cell-selected state at the given cell
	function enterCellSelected(row: number, col: number) {
		const cols = visibleColumns();
		if (row < 0 || col < 0 || col >= cols.length) return;
		// Multi-select exists in navigation mode only: editing a cell is about one row
		clearSelection();

		// Initialize editable records if not active
		if (!editableActive) {
			editableRecords = toEditableRecords();
			editableActive = true;
		}

		if (row >= displayRecords.length) return;

		currentCellRow = row;
		currentCellCol = col;
		selectedIndex = row;
		cellState = 'cell-selected';
		cellEditSnapshot = undefined;

		// Focus the cell-selected div
		focusCellSelectedElement(row, col);
	}

	// A repeater field with editable: false, or a FlowField (computed), can be selected and
	// copied, never changed; nor can a field the page's OnAfterGetRecord trigger made read-only
	// for the row (`_field_states`, sent with each row of a page with record triggers)
	function isCellEditable(field: Field | undefined, record?: Record<string, any>): boolean {
		return !!field && field.editable !== false && !(page.page.flow_fields ?? []).includes(field.source) && rowFieldEditable(record, field.source);
	}

	// Enter cell-editing state from cell-selected
	function enterCellEditing(clearContent: boolean = false, typedChar?: string) {
		if (cellState !== 'cell-selected') {
			openLookupOnEdit = false;
			return;
		}

		const cols = visibleColumns();
		const field = cols[currentCellCol];
		const record = displayRecords[currentCellRow];
		if (!field || !record || !isCellEditable(field, record)) return;

		// Snapshot current value for Escape revert
		cellEditSnapshot = record[field.source];

		if (clearContent) {
			record[field.source] = typedChar ?? '';
			editableRecords = [...editableRecords];
		}

		cellState = 'cell-editing';
		// Cursor at the end of the text, never select-all: F2/F8/double-click keep the
		// content to be amended (PAY-TERM01 -> Backspace -> PAY-TERM02); a typed character
		// starts the new content with the cursor after it
		focusCell(currentCellRow, currentCellCol, false);
	}

	// A lookup cell entered with Alt+↓ or its ▼ opens its dropdown; F2, typing or a
	// double-click only edit (the lookup never opens just because the cursor arrived)
	let openLookupOnEdit = $state(false);
	$effect(() => {
		if (cellState !== 'cell-editing') openLookupOnEdit = false;
	});

	// Exit cell-editing back to cell-selected
	function exitEditingToCellSelected(revert: boolean) {
		if (cellState !== 'cell-editing') return;

		if (revert && cellEditSnapshot !== undefined) {
			const cols = visibleColumns();
			const field = cols[currentCellCol];
			if (field && displayRecords[currentCellRow]) {
				displayRecords[currentCellRow][field.source] = cellEditSnapshot;
				editableRecords = [...editableRecords];
			}
		}

		cellState = 'cell-selected';
		cellEditSnapshot = undefined;
		focusCellSelectedElement(currentCellRow, currentCellCol);
	}

	// Exit to navigation mode. focusPage = false when the user moved the focus elsewhere
	// (e.g. clicked the search box): keep it there.
	function exitToNavigation(focusPage: boolean = true) {
		// Clean up empty new rows
		cleanupEmptyNewRows();

		// The cell cursor stays in the column edited last
		if (currentCellCol >= 0) cursorCol = currentCellCol;
		cellState = 'navigation';
		currentCellRow = -1;
		currentCellCol = -1;
		cellEditSnapshot = undefined;
		editableRecords = [];
		editableActive = false;

		if (focusPage) listPageElement?.focus();
	}

	// A subpage whose card left edit mode (its page is no longer editable): the lines leave it too
	$effect(() => {
		if (subpage && !page.page.editable && cellState !== 'navigation') {
			untrack(() => exitToNavigation(false));
		}
	});

	// Confirm current cell value and move to target cell (enters cell-selected at target)
	async function confirmAndMoveTo(targetRow: number, targetCol: number) {
		const cols = visibleColumns();
		const prevRow = currentCellRow;
		const prevCol = currentCellCol;
		const record = displayRecords[prevRow];
		// Remember the target row itself: saving can reorder the displayed rows (column sort)
		const targetRecord = displayRecords[targetRow];

		// Immediately transition state to prevent blur handler from interfering
		cellState = 'cell-selected';
		cellEditSnapshot = undefined;

		// Apply Code uppercase and save the previous cell
		if (record) {
			const field = cols[prevCol];
			if (field && isCodeType(fieldTypes[field.source]) && typeof record[field.source] === 'string') {
				record[field.source] = record[field.source].toUpperCase();
			}
			await handleCellBlur(record, prevRow, field?.source, targetRecord !== record);
		}

		// Clean up empty new row if leaving it
		if (record && isEmptyNewRecord(record) && targetRecord !== record) {
			editableRecords = editableRecords.filter((r) => r !== record);
		}

		// Find the target row again (by identity), then clamp to the valid range
		let adjustedTargetRow = targetRecord ? displayIndexOf(targetRecord) : targetRow;
		if (adjustedTargetRow < 0) adjustedTargetRow = targetRow;
		// Outside the loaded window (or near its edge): load the window around it first
		if (onwindow && needsShift(adjustedTargetRow, rowsPerPage(), records.length, windowOffset, total)) {
			const index = await windowIndexOf(windowOffset + adjustedTargetRow);
			if (index >= 0) adjustedTargetRow = index;
		}
		adjustedTargetRow = Math.max(0, Math.min(adjustedTargetRow, displayRecords.length - 1));
		const adjustedTargetCol = Math.max(0, Math.min(targetCol, cols.length - 1));

		// Enter cell-selected at target
		enterCellSelected(adjustedTargetRow, adjustedTargetCol);
	}


	// Track saving state to prevent concurrent saves
	let isSaving = $state(false);
	// Saves confirmed while another save runs, in order. A queue, not a single slot: with
	// one slot a third quick edit overwrote the waiting one and that edit was never saved.
	let pendingSaves: Array<{ record: Record<string, any>; rowIndex: number; fieldName?: string; leavingRow?: boolean }> = [];

	// Header save indicator ("Saving..." / "✓ Saved"), the only feedback that a row committed
	let saveState = $state<'idle' | 'saving' | 'saved'>('idle');
	let savedTimeout: ReturnType<typeof setTimeout> | undefined;

	// Auto-save when a cell value is confirmed (record entry):
	// - Existing record: MODIFY.
	// - New record: a field the user changed is first validated server-side together with the
	//   whole in-progress record, so its OnValidate trigger can fill sibling fields. The record
	//   is then INSERTed as soon as it has a user edit and values for its required primary key
	//   fields — while the cursor is still on the row, not when the row is left. Until then it
	//   stays uncommitted; an untouched new row is discarded when the user leaves it.
	// - Pages with delayed_insert (DelayedInsert) insert only when leavingRow is true: the
	//   user moved to another row, past the last row, or out of the table.
	// A list to pick from (a lookup's New, RunModal in lookup mode): Enter in a cell saves the
	// line — inserting a new one — and picks it. false: nothing to pick (an untouched new row)
	async function pickFromCell(rowIndex: number, colIndex: number): Promise<boolean> {
		const record = displayRecords[rowIndex];
		if (!pickOnEnter || !record || isEmptyNewRecord(record)) return false;
		const field = visibleColumns()[colIndex];
		if (field && isCodeType(fieldTypes[field.source]) && typeof record[field.source] === 'string') {
			record[field.source] = record[field.source].toUpperCase();
		}
		cellState = 'cell-selected';
		await handleCellBlur(record, rowIndex, field?.source, true);
		if (record._isNew === true) return true; // not saved: the error is shown, the line stays
		onrowclick?.(record, cardNavigationQuery);
		return true;
	}

	// A field's OnAfterValidate (on_after_validate): after the field's value is saved the page runs
	// its function with the saved record — quietly, its questions and the page it opens show (a
	// Reserve = Always line reserves); the list reloads when the function changed something
	let fieldRunner = $state<ObjectRunner | undefined>(undefined);
	function runAfterValidate(fieldName: string | undefined, savedRecord: Record<string, any> | undefined) {
		if (!fieldName || !savedRecord) return;
		const fn = page.page.layout.repeater?.fields?.find((f) => f.source === fieldName)?.on_after_validate;
		if (fn) void fieldRunner?.run(fn, savedRecord, { quiet: true });
	}

	// A field function changed the lines (the extended text a line's No. inserted): the page
	// reloads (also the card's totals); in a cell mode the list shows its editable copy of the
	// rows, so the copy is read again from the reloaded window, keeping rows not saved yet
	async function refreshAfterFieldFunction() {
		onaction?.('Refresh');
		if (!editableActive || !onwindow) return;
		const unsaved = editableRecords.filter((r) => r._isNew);
		await loadWindow({ offset: windowOffset, limit: windowSize(rowsPerPage()) });
		if (!editableActive) return;
		editableRecords = [...toEditableRecords(), ...unsaved];
		// the rebuilt rows replaced the cell that had the focus: give it back, unless the user
		// has put it somewhere else meanwhile
		await tick();
		const active = document.activeElement;
		if (active && active !== document.body) return;
		if (cellState === 'cell-selected') focusCellSelectedElement(currentCellRow, currentCellCol);
		else if (cellState === 'cell-editing') focusCell(currentCellRow, currentCellCol, false);
	}

	// A field's own lookup (on_lookup, classic OnLookup): its function works on the row as it is
	// (it may open a page); the row takes the record it gives back and saves the field
	async function runFieldLookup(record: Record<string, any>, field: Field) {
		if (!field.on_lookup || !isCellEditable(field, record)) return;
		const data = await fieldRunner?.run(field.on_lookup, stripInternalFields($state.snapshot(record)), { quiet: true });
		const changed = data?.record as Record<string, unknown> | undefined;
		if (!changed) return;
		for (const [key, value] of Object.entries(changed)) {
			record[key] = value;
		}
		await handleCellBlur(record, displayIndexOf(record), field.source);
	}

	async function handleCellBlur(record: Record<string, any>, rowIndex: number, fieldName?: string, leavingRow: boolean = false) {
		if (!page || !editableActive) return;

		// An existing record the user did not change since it was last saved: nothing to
		// validate or save (modifies only changed records). Moving through the cells
		// of a list used to MODIFY every row passed — a write plus a list reload per key.
		if (record._isNew !== true && record._saved && !hasUserEdits(record, record._saved)) return;

		// If already saving, queue this save for later (must check before async validation)
		if (isSaving) {
			pendingSaves.push({ record, rowIndex, fieldName, leavingRow });
			return;
		}

		isSaving = true;

		const isNew = record._isNew === true;

		if (fieldName && isNew) {
			// Validate the user's change with the full record; merge sibling fields the trigger set
			if (!sameFieldValue(record[fieldName], record._pristine?.[fieldName])) {
				try {
					const result = await api.validateField(page.page.source_table, fieldName, record[fieldName], stripInternalFields(record));
					if (!result.valid) {
						toast.error(result.error || `Invalid value for ${fieldName}`);
						record[fieldName] = record._pristine?.[fieldName] ?? '';
						isSaving = false;
						return;
					}
					if (result.record) {
						Object.assign(record, result.record);
					}
				} catch {
					// Validation endpoint failed — skip validation, don't block
				}
			}
		} else if (fieldName) {
			// Validate table_relation fields: check if the value exists in the related table
			// Skip validation for fields using LookupDropdown (it validates internally)
			const fieldDef = page.page.layout.repeater?.fields?.find(f => f.source === fieldName);
			const hasAdvancedLookup = isAdvancedLookup(lookupFor(lookups, fieldName, record));
			const value = record[fieldName];
			if (fieldDef?.table_relation && !hasAdvancedLookup && value && value !== '') {
				try {
					const result = await api.validateField(page.page.source_table, fieldName, value);
					if (!result.valid) {
						toast.error(result.error || `Invalid value for ${fieldName}`);
						record[fieldName] = '';
						isSaving = false;
						return;
					}
				} catch {
					// Validation endpoint failed — skip validation, don't block
				}
			}
		}
		try {
			// Address an existing record by its persisted key: the user may have edited a
			// primary key field, which the backend then renames (Rename)
			const recordId = record._key ?? getRecordId(record, primaryKeyField, primaryKeyFieldsList);

			if (isNew) {
				const pkFields = primaryKeyFieldsList.map(pk => ({
					source: pk,
					required: page.page.layout.repeater?.fields?.find(f => f.source === pk)?.required
				}));
				// DelayedInsert pages: keep the row uncommitted until the user leaves it — unless the
				// field has an OnAfterValidate, whose function works on the saved line (the classic
				// subforms save the record first there: CurrForm.SAVERECORD)
				const hasAfterValidate = !!page.page.layout.repeater?.fields?.find((f) => f.source === fieldName)?.on_after_validate;
				if (page.page.delayed_insert && !leavingRow && !hasAfterValidate) {
					return;
				}
				if (!shouldInsertNewRecord(record, record._pristine ?? {}, pkFields, page.page.auto_key)) {
					return;
				}

				const tempId = record._tempId;
				saveState = 'saving';
				const savedRecord = await api.insertRecord(page.page.source_table, stripInternalFields(record), rowPageId());
				// Update the row in place, keeping _tempId so Svelte's keyed each stays stable.
				// Find it by _tempId: an await can race with rows being removed or with
				// exitToNavigation() clearing editableRecords.
				const savedIndex = editableRecords.findIndex(r => r._tempId === tempId);
				if (savedRecord && savedIndex >= 0) {
					Object.assign(editableRecords[savedIndex], savedRecord);
					delete editableRecords[savedIndex]._isNew;
					delete editableRecords[savedIndex]._pristine;
					editableRecords[savedIndex]._key = getRecordId(savedRecord, primaryKeyField, primaryKeyFieldsList);
					editableRecords[savedIndex]._saved = deepCopy(stripInternalFields(editableRecords[savedIndex]));
				}
				markSaved();
				// Trigger parent update if callback exists
				if (onsave) {
					await onsave(savedRecord, true);
				}
				runAfterValidate(fieldName, savedRecord);
			} else if (recordId !== undefined) {
				// Existing record - update it (recordId may be "" for a blank-PK setup record)
				const _tempId = record._tempId;
				saveState = 'saving';
				// Only the row's fields changed since it was loaded or saved (_saved): a field changed
				// on the server meanwhile is not written back with the list's old value
				const changes = record._saved ? changedFields(stripInternalFields(record), record._saved) : stripInternalFields(record);
				const savedRecord = await api.modifyRecord(page.page.source_table, recordId, changes, rowPageId());
				// Update the row object itself (not by index: the displayed order can differ from
				// editableRecords, and an await can race with exitToNavigation() clearing it;
				// updating a detached row is harmless). Keep any _tempId.
				if (savedRecord) {
					Object.assign(record, savedRecord);
					if (_tempId) record._tempId = _tempId;
					record._key = getRecordId(savedRecord, primaryKeyField, primaryKeyFieldsList);
					record._saved = deepCopy(stripInternalFields(record));
				}
				markSaved();
				// Trigger parent update if callback exists
				if (onsave) {
					await onsave(savedRecord, false);
				}
				runAfterValidate(fieldName, savedRecord);
			}
		} catch (err) {
			console.error('Error saving cell:', err);
			saveState = 'idle';
			const message = err instanceof Error ? err.message : t(ERR.FAILED_SAVE_RECORD);
			toast.error(message);
			// Revert the cell to its last saved values
			const originalRecord = record._saved ?? records.find(r => getRecordId(r, primaryKeyField, primaryKeyFieldsList) === (record._key ?? getRecordId(record, primaryKeyField, primaryKeyFieldsList)));
			if (!isNew && originalRecord) {
				// Existing record - revert the row to its saved values (temp flags are kept)
				Object.assign(record, deepCopy(originalRecord));
			}
			// A new record that failed to insert stays uncommitted and editable;
			// the insert is retried on the next confirmed cell
		} finally {
			isSaving = false;
			// Process the next queued save
			const next = pendingSaves.shift();
			if (next) {
				// Use setTimeout to avoid stack overflow
				setTimeout(() => handleCellBlur(next.record, next.rowIndex, next.fieldName, next.leavingRow), 0);
			}
		}
	}

	// Show the "Saved" indicator briefly after an insert/modify completes
	function markSaved() {
		saveState = 'saved';
		if (savedTimeout) clearTimeout(savedTimeout);
		savedTimeout = setTimeout(() => {
			saveState = 'idle';
		}, 1500);
	}

	// Create a new, not yet inserted row (OnNewRecord). It starts blank and is filled
	// with the table's defaults from the init endpoint when they arrive; if that fails it stays
	// blank so data entry is never blocked. The initial values are kept in _pristine: only
	// changes away from them count as user edits, so defaults never trigger an insert.
	// AutoSplitKey: the line number (the last primary key field) for a new row next to xRec —
	// below it: halfway to the next line (10000 more at the end), above it (a new line in cell
	// mode): halfway to the line before. Calculated once, when the row is created.
	function autoSplitKeyValue(xRec?: Record<string, any>, below = true): Record<string, any> {
		if (!page.page.auto_split_key || primaryKeyFieldsList.length === 0) return {};
		const field = primaryKeyFieldsList[primaryKeyFieldsList.length - 1];
		const index = xRec ? displayRecords.indexOf(xRec) : -1;
		const value = below || index < 0 ? newLineNo(displayRecords, index, field) : newLineNoAbove(displayRecords, index, field);
		if (value === null) {
			toast.error(t(ERR.NO_ROOM_FOR_LINE));
			return {};
		}
		return { [field]: value };
	}

	// Values a new record gets: the list's filters on one exact value (classic: a field filtered
	// to one value is set to it — Exchange Rates opened for a currency), then a subpage's link
	// values. Code, Text and number fields, and options filtered by their number (dates,
	// booleans and option captions are in the user's format).
	const newRowValues = $derived.by(() => {
		const accept = (field: string) => /^(types\.)?(code|text|int|int64|decimal)$/i.test(fieldTypes[field] ?? '') || !!options[field];
		const values: Record<string, any> = singleValueFilters(currentFilters, accept);
		for (const field of Object.keys(values)) {
			if (options[field]) {
				if (/^\d+$/.test(values[field])) values[field] = Number(values[field]);
				else delete values[field];
			} else if (isCodeType(fieldTypes[field])) values[field] = String(values[field]).toUpperCase();
		}
		return { ...values, ...newRecordDefaults };
	});

	// xRec: the row the new one is inserted next to (below it when below) — OnNewRecord page
	// triggers take values from it
	function createNewRecord(xRec?: Record<string, any>, below = true): Record<string, any> {
		const tempId = `new-${Date.now()}-${Math.random().toString(36).substr(2, 9)}`;
		// All repeater fields start as empty strings so composite PK fields are always defined
		const blank: Record<string, any> = {};
		for (const f of page.page.layout.repeater?.fields ?? []) {
			blank[f.source] = '';
		}
		// A subpage's link values (the card's key), and the line number (AutoSplitKey): part
		// of the new row from the start, not user edits
		const splitKey = autoSplitKeyValue(xRec, below);
		Object.assign(blank, newRowValues, splitKey);
		void applyNewRecordDefaults(tempId, blank, xRec, below, splitKey);
		return { ...blank, _isNew: true, _tempId: tempId, _pristine: { ...blank } };
	}

	// Saves still running or queued finish first (at most a few seconds): the page's
	// OnNewRecord triggers see the line just entered (Comment Sheet: only the first comment
	// gets the work date)
	async function waitForSaves(maxMs = 5000) {
		await new Promise((resolve) => setTimeout(resolve, 0)); // the leaving row's save starts first
		const start = Date.now();
		while ((isSaving || pendingSaves.length > 0) && Date.now() - start < maxMs) {
			await new Promise((resolve) => setTimeout(resolve, 25));
		}
	}

	async function applyNewRecordDefaults(tempId: string, blank: Record<string, any>, xRec?: Record<string, any>, below = true, splitKey: Record<string, any> = {}) {
		let defaults: Record<string, any>;
		if (page.page.has_new_record_triggers) await waitForSaves();
		try {
			defaults = await api.initRecord(page.page.source_table, newRecordContext(page.page, xRec, below, { ...newRowValues, ...splitKey }));
		} catch (err) {
			console.error('Failed to initialize new record, keeping it blank:', err);
			return;
		}
		const row = editableRecords.find(r => r._tempId === tempId);
		if (!row || row._isNew !== true || !defaults) return;
		const fixedKeys = new Set([...Object.keys(newRowValues), ...Object.keys(splitKey)]);
		for (const [key, value] of Object.entries(defaults)) {
			// Never overwrite what the user already typed while the defaults were loading, nor
			// the link values and the line number
			if (fixedKeys.has(key)) continue;
			if (sameFieldValue(row[key], blank[key])) {
				row[key] = value;
			}
		}
		// Untouched: the defaults, with the link values and the line number the row started with
		// (/init does not know them — line_no 0 there must not make the row look edited)
		const fixed = Object.fromEntries([...fixedKeys].filter((key) => key in blank).map((key) => [key, blank[key]]));
		row._pristine = { ...blank, ...defaults, ...fixed };
		editableRecords = [...editableRecords];
	}

	// Check if a record is an untouched new record (marked as new, no user edits beyond its defaults)
	function isEmptyNewRecord(record: Record<string, any>): boolean {
		return record._isNew === true && !hasUserEdits(record, record._pristine ?? {});
	}

	// Remove empty new rows from editableRecords
	function cleanupEmptyNewRows() {
		if (!editableRecords.some((r) => isEmptyNewRecord(r))) return;
		// Keep the current row's identity so its displayed index can be found again
		const current = displayRecords[currentCellRow];
		editableRecords = editableRecords.filter((r) => !isEmptyNewRecord(r));
		if (current) {
			const index = displayIndexOf(current);
			currentCellRow = index >= 0 ? index : Math.min(currentCellRow, displayRecords.length - 1);
		}
	}

	// Tab and Enter in a cell (classic: Enter moves on in the record like Tab): save the cell and go
	// to the next cell — at the row's end into the next row, after the last cell of the last row a new
	// row; with Shift to the previous cell
	function moveToNextCell(rowIndex: number, colIndex: number, back: boolean) {
		const cols = visibleColumns();
		if (back) {
			if (colIndex > 0) {
				confirmAndMoveTo(rowIndex, colIndex - 1);
			} else if (rowIndex > 0 || windowOffset > 0) {
				confirmAndMoveTo(rowIndex - 1, cols.length - 1);
			}
			return;
		}
		if (colIndex < cols.length - 1) {
			confirmAndMoveTo(rowIndex, colIndex + 1);
		} else if (!isLastRow(rowIndex)) {
			confirmAndMoveTo(rowIndex + 1, 0);
		} else {
			// Last column of the last row: save and open a new blank row
			confirmAndAddRow(rowIndex, colIndex);
		}
	}

	// Confirm the cell on the last row and open a new blank row below it — unless the row
	// is itself an untouched new row (no chain of blank rows)
	function confirmAndAddRow(rowIndex: number, colIndex: number) {
		const record = displayRecords[rowIndex];
		if (!record || isEmptyNewRecord(record)) return;
		const field = visibleColumns()[colIndex];
		if (field && isCodeType(fieldTypes[field.source]) && typeof record[field.source] === 'string') {
			record[field.source] = record[field.source].toUpperCase();
		}
		handleCellBlur(record, rowIndex, field?.source, true);
		insertNewRow(true);
	}

	// Insert a new row at cursor position
	function insertNewRow(atEnd: boolean = false) {
		if (!editableActive || page.page.posted) return;

		// Don't create a new row if we're already on an empty new row
		const currentRecord = currentCellRow >= 0 ? displayRecords[currentCellRow] : undefined;
		if (currentRecord && isEmptyNewRecord(currentRecord)) {
			// Already on an empty new row, just focus it
			currentCellCol = 0;
			cellState = 'cell-selected';
			focusCellSelectedElement(currentCellRow, currentCellCol);
			return;
		}

		// Clean up any other empty new rows first
		cleanupEmptyNewRows();

		// Insert at the end, or above the current row (by identity in editableRecords)
		const current = currentCellRow >= 0 ? displayRecords[currentCellRow] : undefined;
		const newRecord = !atEnd && current ? createNewRecord(current, false) : createNewRecord(displayRecords[displayRecords.length - 1], true);
		const currentPos = !atEnd && current ? editableRecords.indexOf(current) : -1;
		const insertPos = currentPos >= 0 ? currentPos : editableRecords.length;
		editableRecords = [...editableRecords.slice(0, insertPos), newRecord, ...editableRecords.slice(insertPos)];

		// Focus the first cell of the new row in cell-selected mode
		currentCellRow = displayIndexOf(newRecord);
		selectedIndex = currentCellRow;
		currentCellCol = 0;
		cellState = 'cell-selected';
		focusCellSelectedElement(currentCellRow, currentCellCol);
	}

	// Handle keyboard in cell-selected mode
	function handleCellSelectedKeyDown(event: KeyboardEvent, rowIndex: number, colIndex: number) {
		const cols = visibleColumns();
		const record = displayRecords[rowIndex];
		if (!record) return;

		const field = cols[colIndex];
		const isBoolean = typeof record[field.source] === 'boolean' || fieldTypes[field.source] === 'bool';
		const hasLookup = lookupFor(lookups, field.source, record)?.columns || lookupFor(lookups, field.source, record)?.simple;
		const hasOptions = !!options[field.source];

		// Alt+ArrowDown / F4 runs a field's own lookup (on_lookup)
		if (field.on_lookup && ((event.key === 'ArrowDown' && event.altKey) || event.key === 'F4')) {
			event.preventDefault();
			void runFieldLookup(record, field);
			return;
		}

		// Alt+ArrowDown on a cell with a drilldown (a FlowField, not editable): its entries
		if (event.key === 'ArrowDown' && event.altKey && !hasLookup && !hasOptions && hasDrilldown(field, record)) {
			event.preventDefault();
			openDrilldown(field, record);
			return;
		}

		// Alt+ArrowDown opens the lookup/option dropdown
		if (event.key === 'ArrowDown' && event.altKey && (hasLookup || hasOptions)) {
			event.preventDefault();
			openLookupOnEdit = true;
			enterCellEditing(false);
			return;
		}

		// Ctrl+Insert or Alt+N to insert new row
		if (isNewRowShortcut(event)) {
			event.preventDefault();
			insertNewRow();
			return;
		}

		// Ctrl+C: Copy cell value to clipboard
		if (event.key === 'c' && event.ctrlKey && !event.shiftKey && !event.altKey) {
			event.preventDefault();
			const value = record[field.source];
			const text = formatCellValue(value, field.source);
			navigator.clipboard.writeText(text);
			return;
		}

		// Ctrl+V: Paste from clipboard into cell
		if (event.key === 'v' && event.ctrlKey && !event.shiftKey && !event.altKey) {
			event.preventDefault();
			if (!isCellEditable(field, record)) return;
			if (isBoolean) return;
			navigator.clipboard.readText().then((text) => {
				record[field.source] = text;
				editableRecords = [...editableRecords];
				enterCellEditing(false);
			});
			return;
		}

		switch (event.key) {
			case 'ArrowUp':
				event.preventDefault();
				if (rowIndex > 0 || windowOffset > 0) {
					confirmAndMoveTo(rowIndex - 1, colIndex);
				}
				break;
			case 'ArrowDown':
				event.preventDefault();
				if (!isLastRow(rowIndex)) {
					confirmAndMoveTo(rowIndex + 1, colIndex);
				} else if (!isEmptyNewRecord(record)) {
					// Past the last row: save current cell, then create a new row (behavior)
					handleCellBlur(record, rowIndex, field.source, true);
					insertNewRow(true);
				}
				break;
			case 'PageDown':
				// Confirm value + move a page down in the same column
				event.preventDefault();
				confirmAndMoveTo(rowIndex + rowsPerPage(), colIndex);
				break;
			case 'PageUp':
				event.preventDefault();
				confirmAndMoveTo(rowIndex - rowsPerPage(), colIndex);
				break;
			case 'ArrowLeft':
				event.preventDefault();
				if (colIndex > 0) {
					// No save, just move selection
					enterCellSelected(rowIndex, colIndex - 1);
				}
				break;
			case 'ArrowRight':
				event.preventDefault();
				if (colIndex < cols.length - 1) {
					// No save, just move selection
					enterCellSelected(rowIndex, colIndex + 1);
				}
				break;
			case 'Tab':
				event.preventDefault();
				moveToNextCell(rowIndex, colIndex, event.shiftKey);
				break;
			case 'Enter':
				event.preventDefault();
				if (pickOnEnter) {
					void pickFromCell(rowIndex, colIndex);
					break;
				}
				// Enter moves on in the record as Tab does (Shift+Enter back), classic
				moveToNextCell(rowIndex, colIndex, event.shiftKey);
				break;
			case 'F2':
				event.preventDefault();
				if (!isBoolean) {
					enterCellEditing(false); // cursor at end, content preserved
				}
				break;
			case 'Delete':
				event.preventDefault();
				if (!isBoolean && isCellEditable(field, record)) {
					record[field.source] = '';
					editableRecords = [...editableRecords];
				}
				break;
			case 'Backspace':
				event.preventDefault();
				if (!isBoolean) {
					enterCellEditing(true); // clear + edit
				}
				break;
			case ' ':
				// Space on boolean: toggle checkbox
				if (isBoolean) {
					event.preventDefault();
					if (!isCellEditable(field, record)) break;
					record[field.source] = !record[field.source];
					editableRecords = [...editableRecords];
					handleCellBlur(record, rowIndex, field.source);
				}
				break;
			case 'F8':
				// Copy from cell above, then edit it with the cursor at the end
				event.preventDefault();
				if (rowIndex > 0 && isCellEditable(field, record)) {
					const aboveRecord = displayRecords[rowIndex - 1];
					const valueBefore = record[field.source];
					record[field.source] = aboveRecord[field.source];
					editableRecords = [...editableRecords];
					if (!isBoolean) {
						enterCellEditing(false); // keeps content, cursor at end
						cellEditSnapshot = valueBefore; // Escape reverts to the value before F8
					}
				}
				break;
			default:
				// Printable character: clear + enter editing with typed char
				if (!isBoolean && event.key.length === 1 && !event.ctrlKey && !event.altKey && !event.metaKey) {
					event.preventDefault();
					enterCellEditing(true, event.key);
				}
				break;
		}
	}

	// Handle keyboard navigation in cell-editing mode
	function handleCellKeyDown(event: KeyboardEvent, rowIndex: number, colIndex: number) {
		const cols = visibleColumns();

		// Alt+ArrowDown / F4 runs a field's own lookup (on_lookup) with the value typed so far
		const lookupField = cols[colIndex];
		if (lookupField?.on_lookup && ((event.key === 'ArrowDown' && event.altKey) || event.key === 'F4')) {
			event.preventDefault();
			const row = displayRecords[rowIndex];
			if (row) {
				cellState = 'cell-selected';
				void runFieldLookup(row, lookupField);
			}
			return;
		}

		// Ctrl+Insert or Alt+N to insert new row
		if (isNewRowShortcut(event)) {
			event.preventDefault();
			insertNewRow();
			return;
		}

		// Skip arrow/key navigation for <select> elements — let browser handle option cycling
		const isSelectElement = event.target instanceof HTMLSelectElement;

		switch (event.key) {
			case 'ArrowUp':
				{
					if (isSelectElement) break; // Let <select> handle its own arrow navigation
					const input = event.target as HTMLInputElement;
					const isTextInput = input.type === 'text' || input.type === 'number';
					let shouldNavigate = !isTextInput;

					if (isTextInput) {
						const textLength = input.value?.length || 0;
						const allSelected = input.selectionStart === 0 && input.selectionEnd === textLength && textLength > 0;
						const atStart = input.selectionStart === 0;
						shouldNavigate = allSelected || !!atStart;
					}

					if (shouldNavigate && (rowIndex > 0 || windowOffset > 0)) {
						event.preventDefault();
						confirmAndMoveTo(rowIndex - 1, colIndex);
					}
				}
				break;
			case 'ArrowDown':
				{
					if (isSelectElement) break; // Let <select> handle its own arrow navigation
					const input = event.target as HTMLInputElement;
					const isTextInput = input.type === 'text' || input.type === 'number';
					let shouldNavigate = !isTextInput;

					if (isTextInput) {
						const textLength = input.value?.length || 0;
						const allSelected = input.selectionStart === 0 && input.selectionEnd === textLength && textLength > 0;
						const atEnd = input.selectionStart === textLength;
						shouldNavigate = allSelected || !!atEnd;
					}

					if (shouldNavigate) {
						event.preventDefault();
						if (!isLastRow(rowIndex)) {
							confirmAndMoveTo(rowIndex + 1, colIndex);
						} else {
							const currentRecord = displayRecords[rowIndex];
							if (!isEmptyNewRecord(currentRecord)) {
								const field = cols[colIndex];
								if (field && isCodeType(fieldTypes[field.source]) && typeof currentRecord[field.source] === 'string') {
									currentRecord[field.source] = currentRecord[field.source].toUpperCase();
								}
								handleCellBlur(currentRecord, rowIndex, field?.source, true);
								insertNewRow(true);
							}
						}
					}
				}
				break;
			case 'ArrowLeft':
				{
					if (isSelectElement) break; // Let <select> handle its own navigation
					const input = event.target as HTMLInputElement;
					const isTextInput = input.type === 'text' || input.type === 'number';
					let shouldNavigate = !isTextInput;

					if (isTextInput) {
						const textLength = input.value?.length || 0;
						const allSelected = input.selectionStart === 0 && input.selectionEnd === textLength && textLength > 0;
						const atStart = input.selectionStart === 0 && input.selectionEnd === 0;
						shouldNavigate = allSelected || atStart;
					}

					if (shouldNavigate && colIndex > 0) {
						event.preventDefault();
						confirmAndMoveTo(rowIndex, colIndex - 1);
					}
				}
				break;
			case 'ArrowRight':
				{
					if (isSelectElement) break; // Let <select> handle its own navigation
					const input = event.target as HTMLInputElement;
					const isTextInput = input.type === 'text' || input.type === 'number';
					let shouldNavigate = !isTextInput;

					if (isTextInput) {
						const textLength = input.value?.length || 0;
						const allSelected = input.selectionStart === 0 && input.selectionEnd === textLength && textLength > 0;
						const atEnd = input.selectionStart === textLength && input.selectionEnd === textLength;
						shouldNavigate = allSelected || atEnd;
					}

					if (shouldNavigate && colIndex < cols.length - 1) {
						event.preventDefault();
						confirmAndMoveTo(rowIndex, colIndex + 1);
					}
				}
				break;
			case 'Tab':
				event.preventDefault();
				moveToNextCell(rowIndex, colIndex, event.shiftKey);
				break;
			case 'PageDown':
				if (isSelectElement) break;
				event.preventDefault();
				confirmAndMoveTo(rowIndex + rowsPerPage(), colIndex);
				break;
			case 'PageUp':
				if (isSelectElement) break;
				event.preventDefault();
				confirmAndMoveTo(rowIndex - rowsPerPage(), colIndex);
				break;
			case 'F2':
				// Exit cell-editing → return to cell-selected (keep current value)
				event.preventDefault();
				exitEditingToCellSelected(false);
				break;
			case 'F8':
				// F8 copies value from the cell above (behavior)
				{
					event.preventDefault();
					const field = cols[colIndex];
					if (rowIndex > 0 && field && isCellEditable(field, displayRecords[rowIndex])) {
						const aboveRecord = displayRecords[rowIndex - 1];
						const currentRecord = displayRecords[rowIndex];
						const valueToCopy = aboveRecord[field.source];

						// Copy the value
						currentRecord[field.source] = valueToCopy;

						// Update the input element directly for immediate visual feedback
						const input = event.target as HTMLInputElement;
						if (input.type === 'checkbox') {
							input.checked = !!valueToCopy;
						} else {
							input.value = valueToCopy ?? '';
						}

						// Trigger reactivity, then put the cursor at the end of the copied text
						editableRecords = [...editableRecords];
						if (input.type !== 'checkbox') focusCell(rowIndex, colIndex, false);
					}
				}
				break;
			case 'Enter':
				event.preventDefault();
				if (pickOnEnter) {
					void pickFromCell(rowIndex, colIndex);
					break;
				}
				// Enter moves on in the record as Tab does (Shift+Enter back), classic
				moveToNextCell(rowIndex, colIndex, event.shiftKey);
				break;
		}
	}

	// Handle keyboard on LookupDropdown wrapper div (bubbles up from LookupDropdown input)
	// Only intercepts Tab/Enter for cell navigation — LookupDropdown handles Arrow/Escape/F4 internally
	function handleLookupCellKeyDown(event: KeyboardEvent, rowIndex: number, colIndex: number) {
		// Skip keys already handled by LookupDropdown (Arrow keys, Escape with open dropdown)
		if (event.defaultPrevented) return;

		const cols = visibleColumns();

		switch (event.key) {
			case 'Tab':
				event.preventDefault();
				moveToNextCell(rowIndex, colIndex, event.shiftKey);
				break;
			case 'Enter':
				// Only handle Enter when dropdown is closed (LookupDropdown preventDefault's Enter when open)
				event.preventDefault();
				if (pickOnEnter) {
					void pickFromCell(rowIndex, colIndex);
					break;
				}
				// Enter moves on in the record as Tab does (Shift+Enter back), classic
				moveToNextCell(rowIndex, colIndex, event.shiftKey);
				break;
			case 'Escape':
				// LookupDropdown handles Escape when dropdown is open (preventDefault).
				// When dropdown is closed, Escape bubbles here — revert and exit editing.
				exitEditingToCellSelected(true);
				break;
			case 'F2':
				event.preventDefault();
				exitEditingToCellSelected(false);
				break;
		}
	}

	// Focus a specific cell input (for cell-editing mode)
	// Put the text cursor at the end of the input's value. Date/time inputs have no text
	// selection (setSelectionRange throws on them), so they are just left focused.
	function placeCursorAtEnd(input: HTMLInputElement) {
		const len = input.value?.length || 0;
		try {
			input.setSelectionRange(len, len);
		} catch {
			// input type without selection support (date, datetime-local, checkbox, ...)
		}
	}

	// Scroll the list so a cell is visible: its row vertically (below the sticky header), and
	// its column horizontally. Used with focus({ preventScroll: true }), which turns off the
	// browser's own scrolling (that one hides rows behind the sticky header).
	function scrollCellIntoView(rowIndex: number, cellElement: HTMLElement) {
		scrollRowIntoView(rowIndex);
		const cell = (cellElement.closest('td') as HTMLElement | null) ?? cellElement;
		const container = cell.closest('.table-container') as HTMLElement | null;
		if (!container) return;
		const box = container.getBoundingClientRect();
		const cellBox = cell.getBoundingClientRect();
		const visibleRight = box.left + container.clientWidth; // excludes vertical scrollbar
		if (cellBox.left < box.left) {
			container.scrollLeft -= box.left - cellBox.left;
		} else if (cellBox.right > visibleRight) {
			container.scrollLeft += cellBox.right - visibleRight;
		}
	}

	function focusCell(rowIndex: number, colIndex: number, selectAll: boolean = true) {
		// Focus as soon as Svelte has updated the DOM: keys typed before the input has the
		// focus are lost (a fixed 50 ms delay dropped characters typed quickly after the first)
		afterRender(() => {
			// Try direct input/select first (regular inputs and simple lookups)
			const input = document.querySelector(
				`input[data-row="${rowIndex}"][data-col="${colIndex}"], select[data-row="${rowIndex}"][data-col="${colIndex}"]`
			) as HTMLInputElement | HTMLSelectElement | null;
			if (input) {
				input.focus({ preventScroll: true });
				scrollCellIntoView(rowIndex, input);
				if (input instanceof HTMLInputElement) {
					if (selectAll) {
						input.select();
					} else {
						placeCursorAtEnd(input);
					}
				}
				return true;
			}
			// Try container div (LookupDropdown/OptionDropdown wrapper) and focus the input inside
			const container = document.querySelector(
				`div[data-row="${rowIndex}"][data-col="${colIndex}"]`
			);
			if (container) {
				scrollCellIntoView(rowIndex, container as HTMLElement);
				const innerInput = container.querySelector('input') as HTMLInputElement | null;
				if (innerInput) {
					innerInput.focus({ preventScroll: true });
					if (selectAll) {
						innerInput.select();
					} else {
						placeCursorAtEnd(innerInput);
					}
				} else {
					// OptionDropdown uses a focusable div[role="combobox"] trigger
					const combobox = container.querySelector('[role="combobox"]') as HTMLElement | null;
					if (combobox) {
						combobox.focus({ preventScroll: true });
					}
				}
				return true;
			}
			return false;
		});
	}

	// Run a DOM step (focus) once Svelte has applied pending state; if its element is not
	// there yet (a component still mounting), try once more a little later
	function afterRender(step: () => boolean) {
		tick().then(() => {
			if (!step()) setTimeout(step, 50);
		});
	}

	// Focus a cell-selected element (div with data-cell-row/data-cell-col)
	function focusCellSelectedElement(row: number, col: number) {
		afterRender(() => {
			const el = document.querySelector(
				`[data-cell-row="${row}"][data-cell-col="${col}"]`
			) as HTMLElement | null;
			if (!el) return false;
			el.focus({ preventScroll: true });
			scrollCellIntoView(row, el);
			return true;
		});
	}


	// Handle blur from cell-editing inputs
	function handleEditingInputBlur() {
		const blurredRow = currentCellRow;
		const blurredCol = currentCellCol;

		setTimeout(() => {
			// Only a blur while still editing means the user left the table. A key or click
			// that moves to another cell first switches to cell-selected and removes this
			// input (which blurs it): that handler saves the cell itself. Treating that blur as
			// "left the table" saved the cell twice and went to navigation mode, whose delayed
			// page focus then took the focus away from the next cell.
			if (cellState !== 'cell-editing') return;

			// If we've moved to a different cell, the transition was already handled
			if (currentCellRow !== blurredRow || currentCellCol !== blurredCol) return;

			// If focus left the table (to another page, or the list's own search box or
			// toolbar), save and exit. Lookup/option dropdowns render inside the cell.
			const table = tableBodyElement?.closest('.table-container');
			if (!table?.contains(document.activeElement)) {
				const cols = visibleColumns();
				const field = cols[blurredCol];
				const record = displayRecords[blurredRow];
				if (record && field) {
					if (isCodeType(fieldTypes[field.source]) && typeof record[field.source] === 'string') {
						record[field.source] = record[field.source].toUpperCase();
					}
					handleCellBlur(record, blurredRow, field.source, true);
				}
				exitToNavigation(false);
			}
		}, 10);
	}

	// A click outside the list while a cell is selected (not typed in) leaves the row as a move
	// to another row does: a new row the user filled in is saved — on a DelayedInsert page it
	// is only inserted when the row is left — and the list goes back to navigation. A click on
	// something that takes no focus (the page title, empty space) moves no focus, so no blur
	// tells the list; while a cell is typed in, the input's blur (handleEditingInputBlur) does.
	$effect(() => {
		if (!editableActive || typeof document === 'undefined') return;
		const onPointerDown = (event: PointerEvent) => {
			if (cellState !== 'cell-selected') return;
			const table = tableBodyElement?.closest('.table-container');
			const target = event.target as Node | null;
			if (!table || !target || table.contains(target)) return;
			const field = visibleColumns()[currentCellCol];
			const record = displayRecords[currentCellRow];
			if (record && field) handleCellBlur(record, currentCellRow, field.source, true);
			exitToNavigation(false);
		};
		document.addEventListener('pointerdown', onPointerDown, true);
		return () => document.removeEventListener('pointerdown', onPointerDown, true);
	});

	// The cell cursor outside edit mode: a column of the cursor row (clicked, or moved to with
	// the arrows, Tab and Enter), or ROW_SELECTOR, the box before the first column — then the
	// whole row is selected. Ctrl+C copies the cursor cell's value, or the row; Edit / Ctrl+E /
	// F2 start editing in the cursor column.
	let cursorCol = $state(0);
	function editColumn(): number {
		return cursorCol >= 0 && cursorCol < visibleColumns().length ? cursorCol : 0;
	}
	// The column shown as the cursor (ROW_SELECTOR, or a column that is still shown)
	function cursorColumn(): number {
		return cursorCol < 0 ? ROW_SELECTOR : Math.min(cursorCol, Math.max(visibleColumns().length - 1, 0));
	}

	// Moves the cell cursor (arrows, Tab, Enter): another column, at a row's end the next or
	// previous row. False when it stays (the list's first or last cell).
	function moveCellCursor(move: CursorMove): boolean {
		const row = currentRow();
		const from = cursorColumn();
		const to = moveCursor({ row, col: from }, move, visibleColumns().length, total);
		if (to.row === row && to.col === from) return false;
		cursorCol = to.col;
		if (to.row !== row) moveToRow(to.row);
		scrollToCursorCell = true;
		return true;
	}

	// After a move of the cell cursor by key, the list scrolls sideways to the cursor cell
	let scrollToCursorCell = $state(false);
	$effect(() => {
		if (!scrollToCursorCell) return;
		void cursorCol;
		void selectedIndex;
		requestAnimationFrame(() => {
			scrollCursorCellIntoView();
			scrollToCursorCell = false;
		});
	});

	// Scrolls the list sideways so the cursor cell is visible (rows scroll with the cursor row)
	function scrollCursorCellIntoView() {
		const cell = tableBodyElement?.querySelector(cursorColumn() === ROW_SELECTOR ? 'tr.selected td.row-selector' : 'tr.selected td.cell-cursor') as HTMLElement | null;
		if (cell) scrollCellIntoView(selectedIndex, cell);
	}

	// The cell cursor's keys are the list's own: not in the search box or on a toolbar button
	function onGrid(event?: KeyboardEvent): boolean {
		const target = event?.target as Element | null;
		return !target || target === listPageElement || !!target.closest?.('.table-container');
	}

	// Handle click on a cell in read-only display
	function handleCellClick(rowIndex: number, colIndex: number, event?: MouseEvent) {
		if (isNavigation) {
			// Ctrl/Shift+click selects rows (stays in navigation mode, also on editable lists)
			if (event && (event.ctrlKey || event.metaKey || event.shiftKey)) {
				handleSelectionClick(rowIndex, event);
				return;
			}
			clearSelection();
			// The lines of a card in edit mode: the click goes into the cell
			if (editOnClick && page.page.editable) {
				enterCellSelected(rowIndex, colIndex);
				return;
			}
			// One click only selects the row and puts the cell cursor in the column: editing
			// starts with Edit / Ctrl+E / F2 there
			cursorCol = colIndex;
			handleRowClick(rowIndex);
		} else {
			// Already in editable state, move to clicked cell
			confirmAndMoveTo(rowIndex, colIndex);
		}
	}

	// A click on a subpage's blank row starts a new line where the trailing blank row would
	const fillerStartsLine = $derived(
		!!page.page.editable && !page.page.posted && (!isNavigation || editOnClick) && !searchQuery.trim()
	);

	// Handle click on the trailing blank row: start a new record at the end
	async function handlePlaceholderRowClick() {
		if (isNavigation && editOnClick) {
			// the lines of a card in edit mode: the blank row starts a new line
			if (!editableActive) {
				editableRecords = toEditableRecords();
				editableActive = true;
			}
			insertNewRow(true);
			selectedIndex = currentCellRow;
			return;
		}
		if (isNavigation) return; // shown in edit mode only
		if (currentCellRow >= 0 && currentCellCol >= 0) {
			// Confirm the cell being left, as a click on any other cell does
			await confirmAndMoveTo(currentCellRow, currentCellCol);
		}
		insertNewRow(true);
		selectedIndex = currentCellRow;
	}

	// Handle delete record
	async function handleDelete() {
		if (selectedRecord) {
			const deleted = selectedRecord;
			// a table whose delete drops more than the record (a Company): its key typed first
			const typeToConfirm = page.page.type_to_delete && !deleted._isNew ? getRecordId(deleted, primaryKeyField, primaryKeyFieldsList) || undefined : undefined;
			confirm.show(
				t(DLG.DELETE_RECORD_TITLE),
				t(DLG.DELETE_RECORD_KEY_CONFIRM, recordKeyText(deleted, primaryKeyFieldsList, captions, options)),
				async () => {
					if (deleted._isNew) {
						// Not saved yet: just drop the row
						editableRecords = editableRecords.filter(r => r !== deleted);
					} else {
						try {
							await ondelete?.(deleted); // deletes and reloads the window (records)
						} catch {
							return; // the error was shown; keep the rows as they are
						}
						// In a cell mode the list shows editableRecords, its editable copy of the rows:
						// rebuild it from the reloaded records (a stale copy kept showing the deleted
						// row), keeping rows that are not saved yet
						if (editableActive) {
							const unsaved = editableRecords.filter(r => r._isNew && r !== deleted);
							editableRecords = [...toEditableRecords(), ...unsaved];
						}
					}
					// Stay on the same position: the record after the deleted one
					const last = displayRecords.length - 1;
					if (last < 0) {
						if (editableActive) exitToNavigation();
						selectedIndex = -1;
						return;
					}
					selectedIndex = Math.min(selectedIndex, last);
					if (editableActive && currentCellRow > last) {
						currentCellRow = last;
						focusCellSelectedElement(currentCellRow, currentCellCol);
					}
				},
				{ typeToConfirm }
			);
		}
	}

	// Handle row click - just select the row
	function handleRowClick(index: number) {
		selectedIndex = index;
		// Give focus to the page so keyboard shortcuts work
		listPageElement?.focus();
	}

	// Open modal card
	async function openModalCard(record: Record<string, any>, editMode: boolean = false) {
		try {
			// Fetch the card page definition
			const response = await fetch(`/api/pages/${page.page.card_page_id}`);
			if (!response.ok) {
				throw new Error(t(ERR.FAILED_LOAD_CARD_PAGE));
			}

			const result = await response.json();
			if (!result.success) {
				throw new Error(result.error || t(ERR.FAILED_LOAD_CARD_PAGE));
			}

			// Deep clone ALL API response data to avoid Svelte reactivity issues
			const pageData = deepCopy(result.data);
			const pageCaptions = result.captions?.fields ? deepCopy(result.captions.fields) : {};
			const pageFieldTypes = result.captions?.field_types ? deepCopy(result.captions.field_types) : {};

			// Use the card page's source table (more reliable)
			const sourceTable = pageData?.page?.source_table || page.page.source_table;

			// Load the record data with options and lookups (for enum/lookup dropdowns)
			const recordId = getRecordId(record, primaryKeyField, primaryKeyFieldsList);

			let opts: Record<string, Record<string, string>> = {};
			let lkps: Record<string, LookupData> = {};
			let recData = { ...record };
			let origRecord = {};
			let isNew = false;

			if (recordId) {
				// Existing record - load it with options/lookups
				// The modal card shows FlowFields for the list's FlowFilters (e.g. Date Filter)
				const recordResult = await api.getRecordWithCaptions(sourceTable, recordId, apiFlowFilters(currentFlowFilters, page.page.flow_filter_fields, locale));
				recData = deepCopy(recordResult.data);
				opts = recordResult.captions?.options ? deepCopy(recordResult.captions.options) : {};
				lkps = recordResult.captions?.lookups ? deepCopy(recordResult.captions.lookups) : {};
				origRecord = deepCopy(recData);
				isNew = false;
			} else {
				// New record - load options/lookups for dropdowns
				isNew = true;
				origRecord = {};
				try {
					const optLkp = await api.getTableOptionsAndLookups(sourceTable);
					opts = optLkp.options ? deepCopy(optLkp.options) : {};
					lkps = optLkp.lookups ? deepCopy(optLkp.lookups) : {};
				} catch (err) {
					console.error('Failed to load options/lookups:', err);
					opts = {};
					lkps = {};
				}
				// The card's OnNewRecord triggers: values from the selected row (the new record
				// goes below it); the filter and link values stay
				const context = newRecordContext(pageData.page, selectedRecord ?? undefined, true, record);
				if (context) {
					try {
						recData = { ...(await api.initRecord(sourceTable, context)), ...record };
					} catch (err) {
						console.error('Failed to initialize the new record:', err);
					}
				}
			}

			// Set all state at once to minimize re-renders
			modalCardPage = pageData;
			modalCaptions = pageCaptions;
			modalFieldTypes = pageFieldTypes;
			modalRecord = recData;
			modalOriginalRecord = origRecord;
			modalIsNewRecord = isNew;
			modalOptions = opts;
			modalLookups = lkps;
			modalOptionsLoaded = true;
			modalInitialEditMode = editMode || isNew;
			modalHadChanges = false;
			modalRecordDeleted = false;

			// Open the modal
			modalOpen = true;
		} catch (err) {
			console.error('Error opening modal card:', err);
			toast.error(t(ERR.FAILED_OPEN_CARD));
		}
	}

	// Close modal
	function closeModal() {
		const hadChanges = modalHadChanges;

		// Close the modal
		modalOpen = false;
		modalCardPage = null;
		modalRecord = {};
		modalIsNewRecord = false;
		skipNextAutoSave = false;
		modalCaptions = {};
		modalFieldTypes = {};
		modalOptions = {};
		modalLookups = {};
		modalOptionsLoaded = false;
		modalHadChanges = false;
		modalRecordDeleted = false;
		modalSaveBlocked = false;
		modalSaveBlockedMessage = '';

		// Refresh the list if changes were made
		if (hadChanges) {
			onaction?.('Refresh');
		}
	}

	// Clear error and reset the form for a fresh new record
	function handleClearError() {
		modalRecord = {};
		modalSaveBlocked = false;
		modalSaveBlockedMessage = '';
		modalIsNewRecord = true;
	}

	// Show save toast with debounce to prevent duplicates
	function showSaveToast() {
		const now = Date.now();
		if (now - lastSaveToastTime > 500) {
			toast.success(t(MSG.RECORD_SAVED));
			lastSaveToastTime = now;
		}
	}

	// Handle save from modal - returns true if save happened, false otherwise
	async function handleModalSave(savedRecord: Record<string, any>, opts?: { leavingKey?: boolean }): Promise<boolean> {
		if (!modalCardPage || !modalOpen || modalSaving || modalRecordDeleted) {
			return false; // Prevent saves when modal closed, concurrent saves, or after delete
		}

		// Skip if this is a reactive trigger from programmatic update
		if (skipNextAutoSave) {
			skipNextAutoSave = false;
			return false;
		}

		// For existing records, skip save if nothing changed
		if (!modalIsNewRecord && !hasRecordChanged(savedRecord, modalOriginalRecord)) {
			return false;
		}

		// A new record is inserted only once its primary key is filled in (Record Entry rule):
		// until then field changes stay on the form (e.g. a browser filling the password field
		// of a new User before the User ID is typed must not insert a record without key)
		if (modalIsNewRecord && !canInsertNewRecord(savedRecord, modalOriginalRecord, primaryKeyFieldsList, page.page.auto_key) && !(page.page.auto_key && opts?.leavingKey)) {
			return false;
		}

		// Save currently focused element before any state changes
		const activeElement = document.activeElement;
		const activeElementId = activeElement instanceof HTMLElement ? activeElement.id : null;

		modalSaving = true;
		// The values as sent: the server's changes (triggers) are taken over afterwards
		const sentRecord = deepCopy(savedRecord);
		try {
			// An existing record is addressed by its key as loaded: the form may hold a changed
			// key (rename, ), which the record does not have until this modify saves it
			const recordId = getRecordId(modalIsNewRecord ? savedRecord : modalOriginalRecord, primaryKeyField, primaryKeyFieldsList);

			if (modalIsNewRecord) {
				// Insert new record
				const responseData = await api.insertRecord(page.page.source_table, savedRecord);
				applyServerValues(savedRecord, sentRecord, responseData);
				// Add the new record to the list
				records = [...records, responseData];
				// After first save, it's no longer a new record
				modalIsNewRecord = false;
				// Update original to current for future change detection
				modalOriginalRecord = deepCopy(responseData);
				modalHadChanges = true;
				// Don't show toast for auto-save - it's disruptive during data entry
				// The CardPage has a subtle "Saved" indicator in the header
			} else {
				// Update existing record
				// Only the fields changed since the card was loaded: a field changed on the server
				// meanwhile (a job's status the scheduler set) is not written back
				const responseData = await api.modifyRecord(page.page.source_table, recordId!, changedFields(savedRecord, modalOriginalRecord));
				applyServerValues(savedRecord, sentRecord, responseData);

				// Update the record in the list without full refresh
				const index = records.findIndex(r => getRecordId(r, primaryKeyField, primaryKeyFieldsList) === recordId);
				if (index !== -1) {
					records[index] = responseData;
				}
				// Update original for future change detection
				modalOriginalRecord = deepCopy(responseData);
				modalHadChanges = true;
				// No toast for modifications - too noisy with auto-save
			}
			// The form record is not replaced (that would lose the focus): applyServerValues
			// updated only the fields the server changed, in place

			// Don't close modal - keep it open like classic ERP
			// Restore focus if it was lost during state updates
			if (activeElementId) {
				setTimeout(() => {
					const element = document.getElementById(activeElementId);
					if (element && document.activeElement !== element) {
						element.focus();
					}
				}, 0);
			}
			return true; // Save happened
		} catch (err) {
			console.error('Error saving modal record:', err);
			const message = err instanceof Error ? err.message : t(ERR.FAILED_SAVE_RECORD);
			toast.error(message);

			// Block further edits if this was a new record that failed to save
			// (likely because the record already exists)
			// Use setTimeout to avoid Svelte prop update issues during error handling
			if (modalIsNewRecord) {
				setTimeout(() => {
					if (modalOpen) { // Only update if modal is still open
						modalSaveBlocked = true;
						modalSaveBlockedMessage = message;
					}
				}, 0);
			}

			return false; // Save failed
		} finally {
			modalSaving = false;
		}
	}

	// Handle actions from modal card
	async function handleModalAction(actionName: string) {
		if (!modalCardPage) return;

		switch (actionName) {
			case 'Back to List':
				// Close modal and return to list (triggered by Esc key or Back to List button)
				closeModal();
				break;
			case 'Delete': {
				const deleteRecordId = getRecordId(modalRecord, primaryKeyField, primaryKeyFieldsList);
				if (!deleteRecordId) break;
				// Same translated confirmation as Delete on the list (not the browser's confirm())
				// a table whose delete drops more than the record (a Company): its key typed first
				const typeToConfirm = page.page.type_to_delete ? deleteRecordId : undefined;
				confirm.show(t(DLG.DELETE_RECORD_TITLE), t(DLG.DELETE_RECORD_KEY_CONFIRM, recordKeyText(modalRecord, primaryKeyFieldsList, captions, options)), async () => {
					// Mark as deleted BEFORE the API call to prevent any pending auto-saves
					modalRecordDeleted = true;
					try {
						await api.deleteRecord(page.page.source_table, deleteRecordId, typeToConfirm);
						// Closing with changes reloads the list window (rows and record count)
						modalHadChanges = true;
						closeModal();
						toast.success(t(MSG.RECORD_DELETED_SUCCESS));
					} catch (err) {
						console.error('Delete error:', err);
						toast.error(err instanceof Error && err.message ? err.message : t(ERR.FAILED_DELETE));
						// Reset flag if delete failed
						modalRecordDeleted = false;
					}
				}, { typeToConfirm });
				break;
			}
			case 'Refresh':
				// Reload the modal record with options
				const refreshRecordId = getRecordId(modalRecord, primaryKeyField, primaryKeyFieldsList);
				if (refreshRecordId) {
					try {
						const refreshResult = await api.getRecordWithCaptions(page.page.source_table, refreshRecordId, apiFlowFilters(currentFlowFilters, page.page.flow_filter_fields, locale));
						modalRecord = refreshResult.data;
						modalOptions = refreshResult.captions?.options || {};
					} catch (err) {
						console.error('Refresh error:', err);
					}
				}
				break;
		}
	}

	// Handle primary key click - open the card
	async function handlePrimaryKeyClick(index: number) {
		selectedIndex = index;
		// index is a displayed row (search/sort applied), not an index into records
		const record = displayRecords[index];
		// Opened from a codeunit (RunModal): the record is picked, no card opens
		if (record && pickOnEnter) {
			onrowclick?.(record, cardNavigationQuery);
			return;
		}
		if (record && page.page.card_page_id) {
			if (page.page.modal_card) {
				// Open as modal
				await openModalCard(record);
			} else {
				// Navigate to full page
				onrowclick?.(record, cardNavigationQuery);
			}
		}
	}

	// Build keyboard shortcut map from actions
	const shortcutMap = $derived(() => {
		const map: Record<string, () => void> = {};

		allActions().forEach((action) => {
			if (action.shortcut && action.enabled !== false) {
				// Normalize shortcut (e.g., "Esc" -> "Escape") to match keyboard event key names
				const normalizedShortcut = normalizeShortcut(action.shortcut);
				map[normalizedShortcut] = () => handleAction(action.name);
			}
		});
		map[EXPORT_KEY] = () => menuRefs[EXPORT_MENU]?.openMenu();
		// Alt+Shift+letter opens a menu button (its underlined letter)
		barMenus.forEach((menu, i) => {
			const letter = menuLetters[i];
			if (letter && menu.enabled !== false) map[menuShortcut(letter)] = () => menuRefs[menu.name]?.openMenu();
		});

		// Add navigation shortcuts only when in navigation mode
		if (isNavigation) {
			// A plain move collapses a multi-selection to the cursor row
			const plain = (move: () => void) => () => {
				clearSelection();
				move();
			};
			map['ArrowDown'] = plain(moveDown);
			map['ArrowUp'] = plain(moveUp);
			map['Home'] = plain(moveFirst);
			map['End'] = plain(moveLast);
			map['Ctrl+Home'] = plain(moveFirst);
			map['Ctrl+End'] = plain(moveLast);
			map['PageDown'] = plain(movePageDown);
			map['PageUp'] = plain(movePageUp);
			// The cell cursor: Left/Right within the row (Left of the first column: the row
			// selector, the whole row), Tab/Shift+Tab on into the next/previous row
			const cellMove = (move: CursorMove) => (event?: KeyboardEvent): boolean | void => {
				if (!onGrid(event) || displayRecords.length === 0) return false;
				clearSelection();
				// Tab at the list's last cell (Shift+Tab at the first) leaves the list
				if (!moveCellCursor(move) && (move === 'next' || move === 'previous')) return false;
			};
			map['ArrowLeft'] = cellMove('left') as () => void;
			map['ArrowRight'] = cellMove('right') as () => void;
			map['Tab'] = cellMove('next') as () => void;
			map['Shift+Tab'] = cellMove('previous') as () => void;
			// Shift extends the selection from the anchor
			map['Shift+ArrowDown'] = () => extendSelectionTo(currentRow() + 1);
			map['Shift+ArrowUp'] = () => extendSelectionTo(currentRow() - 1);
			map['Shift+PageDown'] = () => extendSelectionTo(currentRow() + rowsPerPage());
			map['Shift+PageUp'] = () => extendSelectionTo(currentRow() - rowsPerPage());
			map['Shift+Home'] = () => extendSelectionTo(0);
			map['Shift+End'] = () => extendSelectionTo(total - 1);
			map['Ctrl+Shift+Home'] = () => extendSelectionTo(0);
			map['Ctrl+Shift+End'] = () => extendSelectionTo(total - 1);
			// Ctrl+A: every record of the list (not in the search box: there it selects the text)
			map['Ctrl+A'] = ((event?: KeyboardEvent) => {
				const target = event?.target;
				if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) return false;
				if (total > 0) selection = selectAll(selection);
			}) as () => void;
			map['Enter'] = ((event?: KeyboardEvent) => {
				if (page.page.card_page_id || pickOnEnter) {
					openCard();
				} else if (page.page.editable && selectedIndex >= 0) {
					enterCellSelected(selectedIndex, editColumn());
				} else {
					// Nothing to open or edit: Enter moves the cell cursor on, as Tab does
					return cellMove('next')(event);
				}
			}) as () => void;
			if (page.page.editable) {
				map['F2'] = () => {
					if (selectedIndex >= 0) enterCellSelected(selectedIndex, editColumn());
				};
				map['Ctrl+E'] = () => {
					if (selectedIndex >= 0) enterCellSelected(selectedIndex, editColumn());
				};
			}
			map['Ctrl+D'] = () => {
				if (multiSelected) handleBulkDelete();
				else if (selectedRecord) handleDelete();
			};
			// Alt+↓ on a cell with a drilldown (a FlowField): the entries behind it
			map['Alt+ArrowDown'] = (() => {
				if (!drilldownAtCursor()) return false;
			}) as () => void;
			// The row menu from the keyboard
			map['Shift+F10'] = openRowMenuAtCursor;
			map['ContextMenu'] = openRowMenuAtCursor;
		}

		return map;
	});

	// Navigation functions. Positions are absolute (offset + window position) so the
	// selection can move past the loaded window; windowIndexOf loads the window around it
	// Keys pressed while a window loads are not lost: they move pendingTarget, and the
	// running move goes on to the latest target once the load is done
	let pendingTarget: number | null = null;

	// Absolute position the next relative move starts from
	function currentRow(): number {
		return pendingTarget ?? windowOffset + Math.max(selectedIndex, 0);
	}

	async function moveToRow(absRow: number) {
		if (displayRecords.length === 0) return;
		const running = pendingTarget !== null;
		pendingTarget = Math.max(0, Math.min(absRow, total - 1));
		if (running) return;
		while (pendingTarget !== null) {
			const target: number = pendingTarget;
			const index = await windowIndexOf(target);
			if (pendingTarget === target) pendingTarget = null;
			selectedIndex = index;
		}
	}

	function moveDown() {
		moveToRow(currentRow() + 1);
	}

	function moveUp() {
		moveToRow(currentRow() - 1);
	}

	// Rows per page for PageUp/PageDown: as many rows as fit in the visible list area
	function rowsPerPage(): number {
		const container = tableBodyElement?.closest('.table-container') as HTMLElement | null;
		const row = tableBodyElement?.querySelector('tr') as HTMLElement | null;
		if (!container || !row || row.offsetHeight === 0) return 10;
		const headerHeight = (container.querySelector('thead') as HTMLElement | null)?.offsetHeight ?? 0;
		return Math.max(1, Math.floor((container.clientHeight - headerHeight) / row.offsetHeight) - 1);
	}

	function movePageDown() {
		moveToRow(currentRow() + rowsPerPage());
	}

	function movePageUp() {
		moveToRow(currentRow() - rowsPerPage());
	}

	// Home / Ctrl+Home: first record of the whole list
	function moveFirst() {
		moveToRow(0);
	}

	// End / Ctrl+End: last record of the whole list
	function moveLast() {
		moveToRow(total - 1);
	}

	async function openCard() {
		// Opened from a codeunit (RunModal): Enter picks the record, no card opens
		if (selectedRecord && pickOnEnter) {
			onrowclick?.(selectedRecord, cardNavigationQuery);
			return;
		}
		if (selectedRecord && page.page.card_page_id) {
			if (page.page.modal_card) {
				// Open as modal
				await openModalCard(selectedRecord);
			} else {
				// Navigate to full page
				onrowclick?.(selectedRecord, cardNavigationQuery);
			}
		}
	}


	// Get visible columns (for rendering) with custom order applied
	const visibleColumns = $derived(() => {
		const fields = (page.page.layout.repeater?.fields || [])
			.map((field, index) => ({ field, index }))
			.filter(item => isItemVisible(item.field, columnCustomizations));

		// Sort by custom order if available
		return fields
			.sort((a, b) => {
				const orderA = columnCustomizations[a.field.source]?.order ?? a.index;
				const orderB = columnCustomizations[b.field.source]?.order ?? b.index;
				return orderA - orderB;
			})
			.map(item => item.field);
	});

	// The list's filters, search and sort (as sent to the server): a card opened from the list
	// navigates through the same records in the same order
	const cardNavigationQuery = $derived(
		navigationQuery({
			filters: apiFieldFilters(currentFilters, (field) => isDateType(fieldTypes[field]), locale),
			fixed_filters: fixedFilters,
			search: searchQuery,
			search_fields: visibleColumns()
				.map((f) => f.source)
				.filter((source) => isSearchable(source)),
			sort_by: sortField ?? undefined,
			sort_order: sortDirection
		})
	);

	// ---- Multi-row selection (navigation mode) ----

	function rowKey(record: Record<string, any> | undefined): string {
		return getRecordId(record, primaryKeyField, primaryKeyFieldsList) ?? '';
	}

	// The list's query — filters, FlowFilters, search, sort — for /ids and "delete all"
	function selectionQuery(): ListOptions {
		return {
			...(cardNavigationQuery ?? {}),
			flow_filters: apiFlowFilters(currentFlowFilters, page.page.flow_filter_fields, locale),
			// a temporary source table: the page fills its rows from its parameters (Navigate)
			...(page.page.source_table_temporary ? { page_id: page.page.id, page_params: pageParams } : {})
		};
	}

	// All keys of the list in its order (cached until the query or the record count changes)
	async function allKeys(): Promise<string[]> {
		const query = selectionQuery();
		const id = JSON.stringify(query) + '#' + total;
		if (allKeysCache?.query !== id) {
			allKeysCache = { query: id, keys: await api.getRecordIDs(page.page.source_table, query) };
		}
		return allKeysCache.keys;
	}

	// Keys of the absolute rows from..to: out of the loaded window, or out of all keys when the
	// range reaches past it
	async function keysBetween(from: number, to: number): Promise<string[]> {
		const lo = Math.min(from, to);
		const hi = Math.max(from, to);
		if (lo >= windowOffset && hi < windowOffset + displayRecords.length) {
			return rangeKeys(displayRecords.map(rowKey), windowOffset, from, to);
		}
		return rangeKeys(await allKeys(), 0, from, to);
	}

	function clearSelection() {
		selection = emptySelection();
	}

	// ---- Click and drag selects rows (navigation mode) ----
	// Pressing the mouse button on a row and moving over other rows selects every row from the
	// first to the one under the mouse; near the top/bottom edge of the list it scrolls on.
	let dragSelect: { anchor: number; lastRow: number } | null = null;
	let dragPointerY = 0;
	let dragScrollTimer: ReturnType<typeof setInterval> | null = null;

	function handleRowMouseDown(index: number, event: MouseEvent) {
		if (!isNavigation || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey) return;
		dragSelect = { anchor: windowOffset + index, lastRow: windowOffset + index };
		dragPointerY = event.clientY;
		event.preventDefault(); // no browser text selection while dragging; the click still happens
		window.addEventListener('mousemove', handleDragMouseMove);
		window.addEventListener('mouseup', endDragSelect, { once: true });
		dragScrollTimer = setInterval(dragAutoScroll, 60);
	}

	async function handleRowDragOver(index: number) {
		if (!dragSelect || !isNavigation) return;
		const row = windowOffset + index;
		if (row === dragSelect.lastRow) return;
		const anchor = dragSelect.anchor;
		dragSelect.lastRow = row;
		selectedIndex = index;
		const keys = await keysBetween(anchor, row);
		if (dragSelect && dragSelect.lastRow === row) selection = selectRange(anchor, keys);
	}

	function handleDragMouseMove(event: MouseEvent) {
		dragPointerY = event.clientY;
	}

	// While dragging near the top or bottom edge, scroll the list and select the row now under
	// the mouse (moving rows under a still mouse fire no mouseenter)
	function dragAutoScroll() {
		const container = tableBodyElement?.closest('.table-container') as HTMLElement | null;
		if (!dragSelect || !container) return;
		const box = container.getBoundingClientRect();
		const header = (container.querySelector('thead') as HTMLElement | null)?.offsetHeight ?? 0;
		let step = 0;
		if (dragPointerY < box.top + header + 24) step = -24;
		else if (dragPointerY > box.bottom - 24) step = 24;
		if (step === 0) return;
		container.scrollTop += step;
		const y = Math.min(Math.max(dragPointerY, box.top + header + 2), box.bottom - 2);
		const row = document.elementFromPoint(box.left + 8, y)?.closest('tr[data-row-index]') as HTMLElement | null;
		if (row?.dataset.rowIndex) handleRowDragOver(Number(row.dataset.rowIndex));
	}

	function endDragSelect() {
		dragSelect = null;
		window.removeEventListener('mousemove', handleDragMouseMove);
		if (dragScrollTimer) clearInterval(dragScrollTimer);
		dragScrollTimer = null;
		listPageElement?.focus();
	}

	// Leaving the page while dragging: stop the scroll timer and listeners
	$effect(() => () => {
		if (dragSelect) endDragSelect();
	});

	// Ctrl+click adds/removes a row, Shift+click selects from the anchor to the row
	async function handleSelectionClick(index: number, event: MouseEvent) {
		const row = windowOffset + index;
		if (event.shiftKey) {
			const anchor = selection.anchor ?? windowOffset + Math.max(selectedIndex, 0);
			selection = selectRange(anchor, await keysBetween(anchor, row));
		} else {
			const current = selectedIndex >= 0 ? rowKey(displayRecords[selectedIndex]) : null;
			const all = selection.all ? await allKeys() : undefined;
			selection = toggleKey(selection, rowKey(displayRecords[index]), row, current, all);
		}
		selectedIndex = index;
		listPageElement?.focus();
	}

	// Shift+arrows/PageUp/PageDown/Home/End: move the cursor, select from the anchor to it
	async function extendSelectionTo(target: number) {
		if (total === 0) return;
		const anchor = selection.anchor ?? currentRow();
		const row = Math.max(0, Math.min(target, total - 1));
		await moveToRow(row);
		selection = selectRange(anchor, await keysBetween(anchor, row));
	}

	// a bulk delete of more records needs their number typed (the server's bulkDeleteTypeCount)
	const bulkDeleteTypeCount = 10;

	// Delete the selected records: one confirmation, one transaction on the server. More than
	// bulkDeleteTypeCount records: the user types their number, and the server deletes them only
	// while the list still has that many (confirm_count)
	function handleBulkDelete() {
		const count = selectedCount;
		const typeCount = count > bulkDeleteTypeCount ? String(count) : undefined;
		const request = {
			...(selection.all ? { all: true } : { keys: [...selection.keys] }),
			...(typeCount ? { confirm_count: count } : {})
		};
		confirm.show(
			t(DLG.DELETE_RECORDS_TITLE),
			t(DLG.DELETE_RECORDS_CONFIRM, count.toLocaleString(locale)),
			async () => {
				try {
					await onbulkdelete?.(request, count); // deletes and reloads the window
				} catch {
					return; // the error (naming the record) was shown; nothing was deleted
				}
				clearSelection();
				allKeysCache = null;
				selectedIndex = Math.min(Math.max(selectedIndex, 0), displayRecords.length - 1);
			},
			{ typeToConfirm: typeCount, typeHint: typeCount ? t(DLG.DELETE_TYPE_COUNT, typeCount) : undefined }
		);
	}

	// ---- Copy/paste of records (page copy_paste_allowed, CopyPasteAllowed) ----

	// Ctrl+C: copy the selected records (or the cursor row) — their stored fields, from the
	// server — into the browser tab's clipboard (pasted with Ctrl+V into a list of the table);
	// returns them (null: nothing copied)
	async function handleCopyRecords(): Promise<Array<Record<string, any>> | null> {
		const request = selection.all
			? { all: true }
			: multiSelected
				? { keys: [...selection.keys] }
				: selectedRecord
					? { keys: [rowKey(selectedRecord)] }
					: null;
		if (!request) return null;
		try {
			const records = await api.copyRecords(page.page.source_table, request, request.all ? selectionQuery() : undefined);
			saveClipboard({ table: page.page.source_table, company: get(currentCompany) ?? '', records });
			return records;
		} catch (err) {
			toast.error(err instanceof Error ? err.message : String(err));
			return null;
		}
	}

	// Ctrl+C outside edit mode: with the cursor in a cell its value as shown; with the row
	// selector or several rows selected the rows — as text into the system clipboard (the
	// shown columns, tab-separated with the captions first, for a spreadsheet) and, on lists
	// that allow it, as records for Ctrl+V
	async function handleCopy() {
		if (displayRecords.length === 0 || selectedIndex < 0) return;
		if (multiSelected || cursorColumn() === ROW_SELECTOR) {
			await copyRows();
			return;
		}
		const field = visibleColumns()[cursorColumn()];
		const record = displayRecords[selectedIndex];
		if (field && record) await copyText(cellText(record, field));
	}

	async function copyRows() {
		const selected = multiSelected
			? displayRecords.filter((r) => isSelected(selection, rowKey(r)))
			: selectedRecord
				? [selectedRecord]
				: [];
		let rows = selected;
		if (page.page.copy_paste_allowed) {
			const records = await handleCopyRecords();
			if (!records) return;
			// All rows selected, more than are loaded: the text from the copied records
			if (records.length > selected.length) rows = records;
		}
		if (rows.length === 0) return;
		const cols = visibleColumns();
		await copyText(
			rowsToTsv(
				cols.map((f) => getFieldCaption(f.source, captions, f.caption)),
				rows.map((r) => cols.map((f) => cellText(r, f)))
			)
		);
		toast.success(rows.length === 1 ? t(MSG.RECORD_COPIED) : t(MSG.RECORDS_COPIED, rows.length.toLocaleString(locale)));
	}

	// A cell's value as the list shows it (an option's caption, a lookup's text, Yes/No)
	function cellText(record: Record<string, any>, field: Field): string {
		const value = record[field.source];
		if (typeof value === 'boolean' || fieldTypes[field.source] === 'bool') return value ? t(BTN.YES) : t(BTN.NO);
		if (options[field.source]) return formatOptionValue(value, options[field.source]);
		const lookup = lookupFor(lookups, field.source, record);
		if (lookup?.rows?.length) return formatLookupValue(value, lookup);
		return formatCellValue(value, field.source);
	}

	// Ctrl+V: insert the copied records into this table — with the key values the list is
	// filtered on (e.g. another role), or as they are in another company; a record whose key
	// exists is replaced (classic). No confirmation, one transaction; the pasted records are
	// selected afterwards.
	function handlePasteRecords() {
		const clip = loadClipboard();
		if (!clip || clip.records.length === 0) {
			toast.info(t(MSG.CLIPBOARD_EMPTY, formatShortcut('Ctrl+C')));
			return;
		}
		if (clip.table !== page.page.source_table) {
			toast.error(t(MSG.CLIPBOARD_OTHER_TABLE, clip.table));
			return;
		}
		const records = recordsToPaste(clip.records, keyValuesFromFilters(currentFilters, primaryKeyFieldsList));
		void (async () => {
			let keys: string[] = [];
			try {
				keys = (await onpaste?.(records)) ?? [];
			} catch {
				return; // the error (naming the record) was shown; nothing was pasted
			}
			if (keys.length > 0) {
				selection = { keys: new Set(keys), all: false, anchor: null };
			}
		})();
	}

	// The records a codeunit marked (classic MARK: the journal batches that could not be
	// posted) become the list's selection
	function markRecords(mark: unknown) {
		if (!Array.isArray(mark) || mark.length === 0) return;
		selection = { keys: new Set(mark.map(String)), all: false, anchor: null };
	}

	// A new filter, search or sort starts a new selection
	$effect(() => {
		void currentFilters;
		void currentFlowFilters;
		void searchQuery;
		void sortField;
		void sortDirection;
		selection = emptySelection();
		allKeysCache = null;
	});

	// Stored fields sort on the server; FlowFields only when the backend lists them as
	// sortable (Sum/Count: sorted by their calculated value)
	function isSortable(fieldSource: string): boolean {
		if (!(page.page.flow_fields ?? []).includes(fieldSource)) return true;
		return (page.page.sortable_flow_fields ?? []).includes(fieldSource);
	}

	// Search runs over stored fields only: a FlowField is computed
	function isSearchable(fieldSource: string): boolean {
		return !(page.page.flow_fields ?? []).includes(fieldSource);
	}

	// ---- Column header menu: sort, filter to this value, clear filter, hide ----
	let columnMenu = $state<{ anchor: HTMLElement; field: Field } | null>(null);

	function setSort(fieldSource: string, direction: 'asc' | 'desc') {
		if (!isSortable(fieldSource)) return;
		sortField = fieldSource;
		sortDirection = direction;
		applySearchAndSort({ sort: { field: fieldSource, direction } });
	}

	function columnMenuItems(field: Field): ColumnMenuItem[] {
		const source = field.source;
		const sortable = isSortable(source);
		// "Filter to this value": the cursor row's value in this column
		const expression = filterValueFor(selectedRecord?.[source]);
		const filtered = currentFilters.some((f) => f.field === source);
		const items: ColumnMenuItem[] = [
			{
				label: t(LIST.SORT_ASC),
				disabled: !sortable,
				checked: sortField === source && sortDirection === 'asc',
				action: () => setSort(source, 'asc')
			},
			{
				label: t(LIST.SORT_DESC),
				disabled: !sortable,
				checked: sortField === source && sortDirection === 'desc',
				action: () => setSort(source, 'desc')
			},
			{
				label: t(LIST.FILTER_TO_VALUE),
				disabled: expression === null,
				separatorBefore: true,
				action: () => onfilter?.(withFilter(currentFilters, source, expression!), currentFlowFilters)
			}
		];
		if (filtered) {
			items.push({
				label: t(LIST.CLEAR_FILTER),
				action: () => onfilter?.(withoutFilter(currentFilters, source), currentFlowFilters)
			});
		}
		items.push({
			label: t(LIST.HIDE_COLUMN),
			separatorBefore: true,
			disabled: visibleColumns().length <= 1,
			action: () => handleSaveCustomizations(hideColumn(columnCustomizations, source))
		});
		return items;
	}

	function openColumnMenu(anchor: HTMLElement, field: Field) {
		columnMenu = columnMenu?.field.source === field.source ? null : { anchor, field };
	}

	// Drag a header onto another one to move the column (saved like the Customize dialog)
	let draggedColumn = $state<string | null>(null);
	let dragOverColumn = $state<string | null>(null);

	function handleColumnDragStart(event: DragEvent, source: string) {
		if (isResizing) {
			event.preventDefault();
			return;
		}
		draggedColumn = source;
		if (event.dataTransfer) {
			event.dataTransfer.effectAllowed = 'move';
			event.dataTransfer.setData('text/plain', source);
		}
	}

	function handleColumnDrop(target: string) {
		const source = draggedColumn;
		draggedColumn = null;
		dragOverColumn = null;
		if (!source || source === target) return;
		// The full column order as shown, hidden columns included
		const order = (page.page.layout.repeater?.fields || [])
			.map((field, index) => ({ field, index }))
			.sort(
				(a, b) =>
					(columnCustomizations[a.field.source]?.order ?? a.index) -
					(columnCustomizations[b.field.source]?.order ?? b.index)
			)
			.map(({ field }) => ({ source: field.source, visible: isItemVisible(field, columnCustomizations) }));
		handleSaveCustomizations(moveColumn(columnCustomizations, order, source, target));
	}

	// Toggle sort on a column (on the server, over all records)
	function handleSort(fieldSource: string) {
		if (!isSortable(fieldSource)) return;
		if (sortField === fieldSource) {
			// Toggle direction if same field
			sortDirection = sortDirection === 'asc' ? 'desc' : 'asc';
		} else {
			// New field, start with ascending
			sortField = fieldSource;
			sortDirection = 'asc';
		}
		applySearchAndSort({ sort: { field: sortField, direction: sortDirection } });
	}

	// Column resize handlers
	function handleResizeStart(e: MouseEvent, fieldSource: string, currentWidth: number) {
		e.preventDefault();
		isResizing = true;
		resizeField = fieldSource;
		resizeStartX = e.clientX;
		resizeStartWidth = currentWidth;

		// Prevent text selection while dragging
		document.body.style.cursor = 'col-resize';
		document.body.style.userSelect = 'none';

		// Add document-level listeners for drag
		document.addEventListener('mousemove', handleResizeMove);
		document.addEventListener('mouseup', handleResizeEnd);
	}

	function handleResizeMove(e: MouseEvent) {
		if (!isResizing || !resizeField) return;

		const delta = e.clientX - resizeStartX;
		const newWidth = Math.max(50, resizeStartWidth + delta); // Minimum 50px width

		columnWidths = {
			...columnWidths,
			[resizeField]: newWidth
		};
	}

	function handleResizeEnd() {
		if (isResizing && resizeField) {
			// Save to localStorage
			const userId = $currentUser?.user_id || 'anonymous';
			saveColumnWidths(userId, page.page.id, columnWidths);
		}

		isResizing = false;
		resizeField = null;

		// Reset cursor and selection
		document.body.style.cursor = '';
		document.body.style.userSelect = '';

		// Remove document-level listeners
		document.removeEventListener('mousemove', handleResizeMove);
		document.removeEventListener('mouseup', handleResizeEnd);
	}

	// Get column width (custom or default from field definition)
	// A column is at least wide enough for its caption's longest word, so a caption wraps between
	// words and never inside one (a width the user dragged stays as it is)
	let headerMeasure = $state<{ font: string; room: number } | null>(null);
	let measureContext: CanvasRenderingContext2D | null | undefined;
	// The widths of the page definition are for 100 %: at a larger font size (Appearance) they
	// grow with it, so captions do not wrap; measured again when the appearance changes
	let fontScale = $state(rootFontScale());
	$effect(() =>
		watchRootLayout(() => {
			const scale = rootFontScale();
			if (scale !== fontScale) fontScale = scale;
			headerMeasure = null;
		})
	);
	$effect(() => {
		const label = listPageElement?.querySelector<HTMLElement>('.th-label, .th-sort span');
		const th = label?.closest('th');
		const menuButton = th?.querySelector<HTMLElement>('.th-content > button:not(.th-sort)');
		if (!label || !th || headerMeasure) return;
		const style = getComputedStyle(th);
		const room = parseFloat(style.paddingLeft) + parseFloat(style.paddingRight) + (menuButton?.offsetWidth ?? 0) + 16;
		headerMeasure = { font: getComputedStyle(label).font, room };
	});
	function captionMinWidth(field: Field): number {
		if (!headerMeasure) return 0;
		measureContext ??= document.createElement('canvas').getContext('2d');
		if (!measureContext) return 0;
		measureContext.font = headerMeasure.font;
		const word = longestCaptionWord(getFieldCaption(field.source, captions, field.caption));
		return Math.ceil(measureContext.measureText(word).width + headerMeasure.room);
	}

	function getColumnWidth(field: Field): number {
		return columnWidths[field.source] ?? Math.max(scaledWidth(field.width ?? 150, fontScale), captionMinWidth(field));
	}

	// Open customize modal
	function handleCustomize() {
		customizeModalOpen = true;
	}

	// Save customizations
	function handleSaveCustomizations(customizations: Record<string, ItemCustomization>) {
		columnCustomizations = customizations;
		const userId = $currentUser?.user_id || 'anonymous';
		savePageCustomizations(userId, page.page.id, customizations);
	}

	// Toggle row numbers
	function handleToggleRowNumbers() {
		showRowNumbers = !showRowNumbers;
		const userId = $currentUser?.user_id || 'anonymous';
		saveRowNumbersPreference(userId, page.page.id, showRowNumbers);
	}

	// Toggle filter pane
	function handleToggleFilters() {
		filterPaneOpen = !filterPaneOpen;
	}

	// Apply filters
	// DrillDown on a FlowField without filters of its own: the server gives the page and the
	// FlowField's filters for the row (a total account's Totaling, the list's FlowFilters)
	async function openFlowFieldDrilldown(field: import('#lib/types/pages.js').Field, record: Record<string, any>) {
		try {
			const result = await api.drilldown(
				page.page.id,
				field.source,
				stripInternalFields($state.snapshot(record)),
				apiFlowFilters(currentFlowFilters, page.page.flow_filter_fields, locale)
			);
			pageNav.open(withReturn(filteredPagePath(result.page_id, result.filters), getRecordId(record, primaryKeyField, primaryKeyFieldsList)));
		} catch (err) {
			toast.error(err instanceof Error ? err.message : String(err));
		}
	}

	// A cell with a drilldown: a saved row's field that drills down (a FlowField also when 0; a
	// drilldown function, on_drilldown, also when blank)
	function hasDrilldown(field: import('#lib/types/pages.js').Field, record: Record<string, any> | undefined): boolean {
		if (!record || record._isNew || !(field.drilldown || field.drilldown_page_field || field.on_drilldown)) return false;
		if (field.on_drilldown) return true;
		const value = record[field.source];
		return !!value || value === 0 || !!page.page.flow_fields?.includes(field.source);
	}

	// DrillDown (a click on the cell, or Alt+↓ on it): the entries behind the value
	function openDrilldown(field: import('#lib/types/pages.js').Field, record: Record<string, any>) {
		// a drilldown function (classic OnDrillDown code): run with the saved row, quietly — the
		// page it opens shows; the list reloads when it changed something
		if (field.on_drilldown) {
			void fieldRunner?.run(field.on_drilldown, stripInternalFields($state.snapshot(record)), { quiet: true });
			return;
		}
		if (field.drilldown_flow_filters) {
			void openFlowFieldDrilldown(field, record);
			return;
		}
		// The page in the row's field with the drilldown's filters (Navigate's No. of Records)
		const url = field.drilldown_page_field
			? runPagePath({ run_page_field: field.drilldown_page_field, run_page_filters: field.drilldown_filters }, record)
			: `/pages/${field.drilldown}?filter=${encodeURIComponent(`${field.drilldown_filter_field}=${record[field.drilldown_filter_value || ''] ?? ''}`)}`;
		if (!url) return;
		// Back to this list, on this record, with Esc or the close button
		pageNav.open(withReturn(url, getRecordId(record, primaryKeyField, primaryKeyFieldsList)));
	}

	// Alt+↓ on the cell cursor's field: its drilldown; false when the cell has none
	function drilldownAtCursor(): boolean {
		if (multiSelected || cursorColumn() === ROW_SELECTOR || selectedIndex < 0) return false;
		const field = visibleColumns()[cursorColumn()];
		const record = displayRecords[selectedIndex];
		if (!field || !hasDrilldown(field, record)) return false;
		openDrilldown(field, record);
		return true;
	}

	function handleApplyFilters(filters: TableFilter[], flowFilters: TableFilter[]) {
		onfilter?.(filters, flowFilters);
	}

	// Close filter pane
	function handleCloseFilterPane() {
		filterPaneOpen = false;
	}

	// Clear search
	function clearSearch() {
		searchQuery = '';
		clearTimeout(searchTimer);
		applySearchAndSort({ search: '' });
		searchInputElement?.focus();
	}

	// Focus search on Ctrl+F
	function handleSearchShortcut(e: KeyboardEvent) {
		if (e.ctrlKey && e.key === 'f') {
			e.preventDefault();
			searchInputElement?.focus({ preventScroll: true });
			searchInputElement?.select();
		}
	}
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div class="list-page" class:embedded={pickOnEnter} class:subpage use:shortcuts={shortcutMap()} tabindex="0" bind:this={listPageElement} onkeydown={handleSearchShortcut} oncontextmenu={(e) => { if (rowMenu) e.preventDefault(); }} role="application" aria-label={page.page.caption}>
	<!-- A subpage has no title (its card section has the caption) and no search box -->
	<PageHeader title={subpage ? '' : page.page.caption} onclose={returnUrl || pageNav.framed || (onclose && !subpage) ? closeList : undefined}>
		{#snippet leftActions()}
			{#each page.page.actions?.filter((a) => a.promoted) || [] as action}
					{#if action.items}
						<!-- A menu button: its items need a record when they run something -->
						<ActionMenu
							bind:this={menuRefs[action.name]}
							{action}
							mnemonic={menuLetter(action)}
							itemDisabled={menuItemDisabled}
							onselect={handleMenuItem}
						/>
					{:else}
					<ActionButton
						caption={action.caption}
						image={action.image}
						shortcut={action.shortcut}
						onclick={() => handleAction(action.name)}
						disabled={actionDisabled(action)}
						title={action.denied ? t(HOME.MENU_NO_PERMISSION) : undefined}
					/>
					{/if}
				{/each}
				{#if moreActions}
					<!-- The actions without a button of their own -->
					<ActionMenu bind:this={menuRefs[moreActions.name]} action={moreActions} mnemonic={menuLetter(moreActions)} itemDisabled={entryDisabled} onselect={runEntry} />
				{/if}

		{/snippet}

		{#snippet rightActions()}
			{#if page.page.editable}
				<!-- Save state indicator - fixed width container to prevent layout shift -->
				<div class="save-state-container">
					<div class="saving-indicator" class:visible={saveState === 'saving'}>
						<svg class="animate-spin h-4 w-4 text-blue-600" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24">
							<circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle>
							<path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path>
						</svg>
						<span class="text-sm text-gray-600 dark:text-gray-400">{t(MSG.SAVING)}</span>
					</div>
					<div class="saved-indicator" class:visible={saveState === 'saved'}>
						<svg class="h-4 w-4 text-green-600" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7" />
						</svg>
						<span class="text-sm text-green-600 dark:text-green-400 font-medium">{t(MSG.SAVED)}</span>
					</div>
				</div>
			{/if}

				<!-- Quick Search -->
				{#if !subpage}
				<div class="search-container">
					<svg
						class="search-icon"
						xmlns="http://www.w3.org/2000/svg"
						fill="none"
						viewBox="0 0 24 24"
						stroke="currentColor"
					>
						<path
							stroke-linecap="round"
							stroke-linejoin="round"
							stroke-width="2"
							d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z"
						/>
					</svg>
					<input
						type="text"
						class="search-input"
						placeholder={t(LIST.SEARCH_PLACEHOLDER, formatShortcut('Ctrl+F'))}
						bind:value={searchQuery}
						bind:this={searchInputElement}
						oninput={handleSearchInput}
					/>
					{#if searchQuery}
						<button
							type="button"
							class="clear-search-btn"
							onclick={clearSearch}
							title={t(LIST.CLEAR_SEARCH)}
						>
							<svg
								xmlns="http://www.w3.org/2000/svg"
								class="h-4 w-4"
								fill="none"
								viewBox="0 0 24 24"
								stroke="currentColor"
							>
								<path
									stroke-linecap="round"
									stroke-linejoin="round"
									stroke-width="2"
									d="M6 18L18 6M6 6l12 12"
								/>
							</svg>
						</button>
					{/if}
				</div>
				{/if}

			<!-- Export to Excel / CSV (Alt+Shift+X) -->
			<ActionMenu bind:this={menuRefs[EXPORT_MENU]} action={exportMenu} mnemonic={exportMnemonic} disabled={exporting} onselect={runExportItem} />

			<!-- Zoom: every field of the cursor row (Ctrl+F8) -->
			<ActionButton caption="" image="Info" active={zoom.open} onclick={() => zoom.toggle()} title={`${t(ZOOM.SHOW)} (${formatShortcut(ZOOM_KEY)})`} />

			<!-- Row Numbers toggle button -->
			<ActionButton caption="" image="Rows" active={showRowNumbers} onclick={handleToggleRowNumbers} title={t(LIST.TOGGLE_ROW_NUMBERS)} />

				<!-- Customize button -->
				<ActionButton caption={t(LIST.CUSTOMIZE)} image="Customize" onclick={handleCustomize} title={t(LIST.CUSTOMIZE_COLUMNS)} />

				<!-- Filter button -->
				<ActionButton caption={t(LIST.FILTER)} image="Filter" active={filterPaneOpen} onclick={handleToggleFilters} title={t(LIST.TOGGLE_FILTERS)}>
					{#snippet after()}
						{#if currentFilters.length + currentFlowFilters.length > 0}
							<span class="px-1.5 py-0.5 text-xs bg-blue-600 text-white rounded-full">
								{currentFilters.length + currentFlowFilters.length}
							</span>
						{/if}
					{/snippet}
				</ActionButton>
		{/snippet}
	</PageHeader>

	<div class="list-content">
		{#if filterPaneOpen}
			<FilterPane
				{page}
				{captions}
				currentFilters={currentFilters}
				{currentFlowFilters}
				onApply={handleApplyFilters}
				onClose={handleCloseFilterPane}
			/>
		{/if}

		<div class="table-container" bind:this={tableContainerElement} onscroll={handleTableScroll}>
		<table class="table">
			<thead>
				<tr>
					<th class="row-selector-header" aria-hidden="true"></th>
					{#if showRowNumbers}
						<th class="row-number-header">#</th>
					{/if}
					{#each visibleColumns() as field}
						<th
							style="width: {getColumnWidth(field)}px"
							class:numeric={isNumberType(fieldTypes[field.source])}
							class:drag-over={dragOverColumn === field.source && draggedColumn !== field.source}
							ondragover={(e) => {
								if (!draggedColumn) return;
								e.preventDefault();
								dragOverColumn = field.source;
							}}
							ondragleave={() => {
								if (dragOverColumn === field.source) dragOverColumn = null;
							}}
							ondrop={(e) => {
								e.preventDefault();
								handleColumnDrop(field.source);
							}}
						>
							<!-- svelte-ignore a11y_no_static_element_interactions -->
							<div
								class="th-content"
								draggable="true"
								title={t(LIST.DRAG_COLUMN)}
								ondragstart={(e) => handleColumnDragStart(e, field.source)}
								ondragend={() => {
									draggedColumn = null;
									dragOverColumn = null;
								}}
							>
								{#if isSortable(field.source)}
									<!-- Clicking the caption sorts (again: the other direction) -->
									<button
										type="button"
										class="th-label th-sort"
										onclick={(e) => {
											e.stopPropagation();
											handleSort(field.source);
										}}
										title={sortField === field.source && sortDirection === 'asc' ? t(LIST.SORT_DESC) : t(LIST.SORT_ASC)}
									>
										<span>{captionWithBreaks(getFieldCaption(field.source, captions, field.caption))}</span>
										{#if sortField === field.source}
											<!-- An arrow, unlike the ▾ of the column menu -->
											<svg class="sort-arrow" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
												{#if sortDirection === 'asc'}
													<path d="M12 19V5M6 11l6-6 6 6"/>
												{:else}
													<path d="M12 5v14M6 13l6 6 6-6"/>
												{/if}
											</svg>
										{/if}
									</button>
								{:else}
									<span class="th-label">{captionWithBreaks(getFieldCaption(field.source, captions, field.caption))}</span>
								{/if}
								<button
									type="button"
									class="column-menu-btn"
									class:open={columnMenu?.field.source === field.source}
									aria-label={t(LIST.COLUMN_MENU)}
									aria-haspopup="menu"
									title={t(LIST.COLUMN_MENU)}
									onclick={(e) => {
										e.stopPropagation();
										openColumnMenu(e.currentTarget, field);
									}}
								>
									<svg class="sort-icon" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
										<path d="M7 10l5 5 5-5H7z"/>
									</svg>
								</button>
							</div>
							<!-- Resize handle -->
							<button
								type="button"
								class="resize-handle"
								aria-label="Resize column"
								tabindex="-1"
								onmousedown={(e) => handleResizeStart(e, field.source, getColumnWidth(field))}
							></button>
						</th>
					{/each}
				</tr>
			</thead>
			<tbody bind:this={tableBodyElement}>
				{#each displayRecords as record, index (getRecordKey(record, primaryKeyField, primaryKeyFieldsList))}
					<!-- svelte-ignore a11y_no_static_element_interactions -->
					<tr
						data-row-index={index}
						onmousedown={(e) => handleRowMouseDown(index, e)}
						oncontextmenu={(e) => handleRowContextMenu(index, e)}
						ondblclick={pickOnEnter ? () => onrowclick?.(record, cardNavigationQuery) : undefined}
						onmouseenter={() => handleRowDragOver(index)}
						class={cn(
							isNavigation ? 'cursor-pointer' : '',
							isNavigation && (multiSelected ? isSelected(selection, rowKey(record)) : selectedIndex === index) && 'selected',
							isNavigation && multiSelected && selectedIndex === index && 'cursor-row',
							record._isNew && 'new-row',
							(windowOffset + index) % 2 === 1 ? 'row-even' : 'row-odd'
						)}
					>
						<!-- The row selector: the cursor here selects the whole row (Ctrl+C copies it) -->
						<!-- svelte-ignore a11y_click_events_have_key_events -->
						<td
							class="row-selector"
							class:row-selector-cursor={isNavigation && !multiSelected && selectedIndex === index && cursorColumn() === ROW_SELECTOR}
							onclick={(e) => {
								if (!isNavigation) return;
								if (e.ctrlKey || e.metaKey || e.shiftKey) {
									handleSelectionClick(index, e);
									return;
								}
								clearSelection();
								cursorCol = ROW_SELECTOR;
								handleRowClick(index);
							}}
						></td>
						{#if showRowNumbers}
							<td class="row-number-cell">{windowOffset + index + 1}</td>
						{/if}
						{#each visibleColumns() as field, colIndex}
							<td data-cursor-col={colIndex} class={cn('p-0 border-r border-b border-gray-200 dark:border-gray-700', isDecimalType(fieldTypes[field.source]) && 'amount', isNumberType(fieldTypes[field.source]) && 'numeric', isNavigation && !multiSelected && selectedIndex === index && cursorColumn() === colIndex && 'cell-cursor')}>
								{#if isCellEditing && currentCellRow === index && currentCellCol === colIndex}
									<!-- Cell-Editing Mode - Active input for this specific cell -->
									{#if typeof record[field.source] === 'boolean' || fieldTypes[field.source] === 'bool'}
										<div class="edit-cell-input flex items-center">
											<input
												type="checkbox"
												data-row={index}
												data-col={colIndex}
												bind:checked={record[field.source]}
												onfocus={() => {
													currentCellRow = index;
													currentCellCol = colIndex;
												}}
												onchange={async () => {
													await handleCellBlur(record, index);
												}}
												onkeydown={(e) => handleCellKeyDown(e, index, colIndex)}
												onblur={handleEditingInputBlur}
											/>
										</div>
									{:else if isAdvancedLookup(lookupFor(lookups, field.source, record))}
										<!-- Advanced lookup with columns - LookupDropdown -->
										<!-- svelte-ignore a11y_no_static_element_interactions -->
										<div data-row={index} data-col={colIndex} class="lookup-cell-wrapper"
											onkeydown={(e) => handleLookupCellKeyDown(e, index, colIndex)}>
											<LookupDropdown
												columns={lookupFor(lookups, field.source, record)!.columns ?? []}
												rows={lookupFor(lookups, field.source, record)!.rows ?? []}
												lazyUrl={lookupFor(lookups, field.source, record)!.lazy_url}
												freeText={lookupFor(lookups, field.source, record)!.free_text}
												newPageId={lookupFor(lookups, field.source, record)!.new_page_id}
												newPath={lookupFor(lookups, field.source, record)!.new_path}
												newKeyField={lookupFor(lookups, field.source, record)!.key_field}
												openOnFocus={openLookupOnEdit}
												value={record[field.source] || ''}
												fieldName={getFieldCaption(field.source, captions, field.caption)}
												captions={captions}
												compact={true}
												onselect={(key) => {
													record[field.source] = key;
													currentCellRow = index;
													currentCellCol = colIndex;
												}}
												onblur={() => {
													handleEditingInputBlur();
												}}
											/>
										</div>
									{:else if lookupFor(lookups, field.source, record)?.simple}
										<!-- Simple lookup - select dropdown -->
										<select
											data-row={index}
											data-col={colIndex}
											class="edit-cell-input"
											value={record[field.source] || ''}
											onfocus={() => {
												currentCellRow = index;
												currentCellCol = colIndex;
											}}
											onchange={(e) => {
												record[field.source] = (e.target as HTMLSelectElement).value;
												handleCellBlur(record, index, field.source);
											}}
											onkeydown={(e) => handleCellKeyDown(e, index, colIndex)}
											onblur={handleEditingInputBlur}
										>
											<option value="">—</option>
											{#each Object.entries(lookupFor(lookups, field.source, record)!.simple ?? {}) as [key, label]}
												<option value={key}>{label}</option>
											{/each}
										</select>
									{:else if options[field.source]}
										<!-- Option field - OptionDropdown -->
										<!-- svelte-ignore a11y_no_static_element_interactions -->
										<div data-row={index} data-col={colIndex} class="lookup-cell-wrapper"
											onkeydown={(e) => handleLookupCellKeyDown(e, index, colIndex)}>
											<OptionDropdown
												options={options[field.source]}
												value={record[field.source]}
												compact={true}
												onselect={(newValue) => {
													record[field.source] = newValue;
													currentCellRow = index;
													currentCellCol = colIndex;
												}}
												onblur={() => {
													handleEditingInputBlur();
												}}
											/>
										</div>
									{:else if isDateTimeType(fieldTypes[field.source])}
										<!-- datetime-local holds local time without a zone; the record keeps RFC3339 -->
										<input
											type="datetime-local"
											autocomplete="off"
											data-row={index}
											data-col={colIndex}
											class="edit-cell-input"
											bind:value={() => toDateTimeInput(record[field.source]), (v) => (record[field.source] = fromDateTimeInput(v))}
											onfocus={() => {
												currentCellRow = index;
												currentCellCol = colIndex;
											}}
											onblur={handleEditingInputBlur}
											onkeydown={(e) => handleCellKeyDown(e, index, colIndex)}
										/>
									{:else if isDateType(fieldTypes[field.source])}
										<!-- the user's date format, short entries, a calendar on Alt+↓ / F4 -->
										<DateInput
											compact
											data-row={index}
											data-col={colIndex}
											class="edit-cell-input"
											value={record[field.source]}
											onchange={(iso) => (record[field.source] = iso)}
											onfocus={() => {
												currentCellRow = index;
												currentCellCol = colIndex;
											}}
											onblur={handleEditingInputBlur}
											onkeydown={(e) => handleCellKeyDown(e, index, colIndex)}
										/>
									{:else if isDecimalType(fieldTypes[field.source])}
										<!-- typed with the user's decimal separator, kept with a dot -->
										<input
											type="text"
											autocomplete="off"
											data-row={index}
											data-col={colIndex}
											class="edit-cell-input"
											bind:value={() => toDecimalInput(record[field.source], locale), (v) => (record[field.source] = fromDecimalInput(v, locale))}
											onfocus={() => {
												currentCellRow = index;
												currentCellCol = colIndex;
											}}
											onblur={handleEditingInputBlur}
											onkeydown={(e) => handleCellKeyDown(e, index, colIndex)}
										/>
									{:else}
										<input
											type={getCellInputType(field)}
											autocomplete={field.masked ? 'new-password' : 'off'}
											data-row={index}
											data-col={colIndex}
											class="edit-cell-input"
											bind:value={record[field.source]}
											onfocus={() => {
												currentCellRow = index;
												currentCellCol = colIndex;
											}}
											onblur={handleEditingInputBlur}
											onkeydown={(e) => handleCellKeyDown(e, index, colIndex)}
										/>
									{/if}
								{:else if (isCellSelected || isCellEditing) && currentCellRow === index && currentCellCol === colIndex}
									<!-- Cell-Selected Mode - Blue border, no cursor, keyboard-driven -->
									<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
									<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
									<!-- svelte-ignore a11y_no_static_element_interactions -->
									{#if typeof record[field.source] === 'boolean' || fieldTypes[field.source] === 'bool'}
										<div
											class="cell-selected-content cell-selected-active"
											tabindex="0"
											data-cell-row={index}
											data-cell-col={colIndex}
											onkeydown={(e) => handleCellSelectedKeyDown(e, index, colIndex)}
										>
											<input type="checkbox" checked={record[field.source]}
												disabled={!isCellEditable(field, record)}
												onclick={() => {
													record[field.source] = !record[field.source];
													handleCellBlur(record, index);
												}}
											/>
										</div>
									{:else if lookupFor(lookups, field.source, record)?.columns || lookupFor(lookups, field.source, record)?.simple}
										<!-- Cell-selected with lookup: show value + dropdown arrow -->
										<div
											class="cell-selected-content cell-selected-active cell-selected-lookup"
											tabindex="0"
											data-cell-row={index}
											data-cell-col={colIndex}
											ondblclick={() => enterCellEditing(false)}
											onkeydown={(e) => handleCellSelectedKeyDown(e, index, colIndex)}
										>
											<span class="cell-selected-lookup-value"><span class="cell-selected-text">{#if lookupFor(lookups, field.source, record)?.rows?.length}{formatLookupValue(record[field.source], lookupFor(lookups, field.source, record))}{:else}{formatCellValue(record[field.source], field.source)}{/if}</span></span>
											{#if isCellEditable(field, record)}
												<!-- svelte-ignore a11y_click_events_have_key_events -->
												<span
													class="cell-selected-lookup-arrow"
													onclick={(e) => {
														e.stopPropagation();
														openLookupOnEdit = true;
														enterCellEditing(false);
													}}
													role="button"
													tabindex="-1"
													aria-label="Open lookup"
												>▼</span>
											{/if}
										</div>
									{:else if options[field.source]}
										<!-- Cell-selected with option: show value + dropdown arrow -->
										<div
											class="cell-selected-content cell-selected-active cell-selected-lookup"
											tabindex="0"
											data-cell-row={index}
											data-cell-col={colIndex}
											ondblclick={() => enterCellEditing(false)}
											onkeydown={(e) => handleCellSelectedKeyDown(e, index, colIndex)}
										>
											<span class="cell-selected-lookup-value"><span class="cell-selected-text">{formatOptionValue(record[field.source], options[field.source])}</span></span>
											{#if isCellEditable(field, record)}
												<!-- svelte-ignore a11y_click_events_have_key_events -->
												<span
													class="cell-selected-lookup-arrow"
													onclick={(e) => {
														e.stopPropagation();
														openLookupOnEdit = true;
														enterCellEditing(false);
													}}
													role="button"
													tabindex="-1"
													aria-label="Open options"
												>▼</span>
											{/if}
										</div>
									{:else if field.on_lookup}
										<!-- Cell-selected with its own lookup (on_lookup): value + arrow -->
										<div
											class="cell-selected-content cell-selected-active cell-selected-lookup"
											tabindex="0"
											data-cell-row={index}
											data-cell-col={colIndex}
											ondblclick={() => enterCellEditing(false)}
											onkeydown={(e) => handleCellSelectedKeyDown(e, index, colIndex)}
										>
											<span class="cell-selected-lookup-value"><span class="cell-selected-text">{formatCellValue(record[field.source], field.source)}</span></span>
											{#if isCellEditable(field, record)}
												<!-- svelte-ignore a11y_click_events_have_key_events -->
												<span
													class="cell-selected-lookup-arrow"
													onclick={(e) => {
														e.stopPropagation();
														void runFieldLookup(record, field);
													}}
													role="button"
													tabindex="-1"
													aria-label="Open lookup"
												>▼</span>
											{/if}
										</div>
									{:else}
										<div
											class="cell-selected-content cell-selected-active"
											tabindex="0"
											data-cell-row={index}
											data-cell-col={colIndex}
											ondblclick={() => enterCellEditing(false)}
											onkeydown={(e) => handleCellSelectedKeyDown(e, index, colIndex)}
										>
											<span class={cn('cell-selected-text', cellStyle(field, record).classes)} style={cellStyle(field, record).style}>{formatCellValue(record[field.source], field.source)}</span>
										</div>
									{/if}
								{:else}
									<!-- Read-only display -->
									<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
									<!-- svelte-ignore a11y_no_static_element_interactions -->
									<!-- svelte-ignore a11y_click_events_have_key_events -->
									<div
										class={cn('read-cell-content', cellStyle(field, record).classes)}
										style={cellStyle(field, record).style}
										onclick={(e) => handleCellClick(index, colIndex, e)}
										onmousedown={(e) => {
											// Ctrl/Shift+click selects rows: no browser text selection
											if (isNavigation && (e.shiftKey || e.ctrlKey || e.metaKey)) e.preventDefault();
										}}
									>
										{#if !rowFieldVisible(record, field.source)}
											<!-- hidden for this row by the page's OnAfterGetRecord trigger -->
										{:else if typeof record[field.source] === 'boolean' || fieldTypes[field.source] === 'bool'}
											{#if page.page.editable && isCellEditable(field, record) && !isNavigation}
												<input type="checkbox" checked={record[field.source]}
													onclick={async (e) => {
														e.stopPropagation();
														// Confirm the cell being left first, as a click on any other cell does —
														// the value typed there (a new line's key) is validated and saved before
														// the box
														if (currentCellRow >= 0 && currentCellCol >= 0) {
															await confirmAndMoveTo(index, colIndex);
														}
														record[field.source] = !record[field.source];
														// The box is saved like any cell: a new line is inserted once its key is
														// complete (never modified before it exists), a saved one modified by its
														// persisted key, and a failed save reverts it
														await handleCellBlur(record, index, field.source);
													}}
												/>
											{:else}
												<!-- Outside edit mode a checkbox only shows the value; the click selects the row -->
												<input type="checkbox" checked={record[field.source]} disabled tabindex="-1" class="pointer-events-none" />
											{/if}
										{:else if field.primary_key && page.page.card_page_id && isNavigation}
											<button
												type="button"
												class="primary-key-link"
												onclick={(e) => {
													e.stopPropagation();
													// Ctrl/Shift+click on the No. selects rows like on any other cell
													if (isNavigation && (e.ctrlKey || e.metaKey || e.shiftKey)) {
														handleSelectionClick(index, e);
														return;
													}
													clearSelection();
													cursorCol = colIndex;
													handlePrimaryKeyClick(index);
												}}
											>
												{formatCellValue(record[field.source], field.source)}
											</button>
										{:else if hasDrilldown(field, record)}
											<button
												type="button"
												class="primary-key-link drilldown-link"
												onclick={(e) => {
													e.stopPropagation();
													openDrilldown(field, record);
												}}
											>
												{formatCellValue(record[field.source], field.source)}
											</button>
											{:else if options[field.source]}
												{formatOptionValue(record[field.source], options[field.source])}
										{:else if lookupFor(lookups, field.source, record)?.rows?.length}
											{formatLookupValue(record[field.source], lookupFor(lookups, field.source, record))}
										{:else}
											{formatCellValue(record[field.source], field.source)}
										{/if}
									</div>
								{/if}
							</td>
						{/each}
					</tr>
				{/each}
				{#if page.page.editable && !page.page.posted && (!isNavigation || editOnClick) && !searchQuery.trim() && !moreBelow && !(displayRecords.length > 0 && isEmptyNewRecord(displayRecords[displayRecords.length - 1]))}
					<!-- trailing blank row, in edit mode only: click it to start a new record -->
					<tr class="placeholder-row" onclick={handlePlaceholderRowClick}>
						<td class="row-selector"></td>
						{#if showRowNumbers}
							<td class="row-number-cell"></td>
						{/if}
						{#each visibleColumns() as _field}
							<td class="p-0 border-r border-b border-gray-200 dark:border-gray-700">
								<div class="read-cell-content"></div>
							</td>
						{/each}
					</tr>
				{/if}
				{#if subpage && !moreBelow}
					<!-- A subpage's blank rows down to its bottom (classic look): not records; a click
					     in edit mode starts a new line at the end, as the trailing blank row -->
					{#each { length: fillerRows } as _, fillerIndex (fillerIndex)}
						<tr class="filler-row" class:startable={fillerStartsLine} aria-hidden="true" onclick={fillerStartsLine ? handlePlaceholderRowClick : undefined}>
							<td class="row-selector"></td>
							{#if showRowNumbers}
								<td class="row-number-cell"></td>
							{/if}
							{#each visibleColumns() as _field}
								<td class="p-0 border-r border-b border-gray-200 dark:border-gray-700">
									<div class="read-cell-content"></div>
								</td>
							{/each}
						</tr>
					{/each}
				{/if}
		</tbody>
		</table>
		</div>
	</div>

	<!-- Footer: calculated fields of the cursor row (a journal's Account Name, Balance) -->
	{#if page.page.footer?.length}
		{@const footerRow = footerRecord()}
		<div class="list-footer">
			{#each page.page.footer as field (field.source)}
				<div class="footer-field" data-footer-field={field.source}>
					<span class="footer-caption">{getFieldCaption(field.source, captions, field.caption)}</span>
					{#if typeof footerRow?.[field.source] === 'boolean'}
						<input type="checkbox" class="footer-value" checked={footerRow[field.source]} disabled />
					{:else}
						<span class={cn('footer-value', footerIsAmount(footerRow?.[field.source], field) && 'amount', (footerIsAmount(footerRow?.[field.source], field) || isNumberType(fieldTypes[field.source])) && 'numeric')}>{footerRow ? formatFooterValue(footerRow[field.source], field) : ''}</span>
					{/if}
				</div>
			{/each}
		</div>
	{/if}

	<div class="status-bar">
		<span class="text-sm text-gray-600 dark:text-gray-400">
			{total === 1 ? t(LIST.RECORD_COUNT_ONE) : t(LIST.RECORD_COUNT, total.toLocaleString(locale))}{searchQuery ? ' ' + t(LIST.FILTERED) : ''}
			{#if isNavigation && multiSelected}
				• {selection.all
					? t(LIST.ALL_SELECTED, total.toLocaleString(locale))
					: t(LIST.SELECTED_COUNT, selectedCount.toLocaleString(locale), total.toLocaleString(locale))}
			{:else if isNavigation && selectedIndex >= 0 && selectedIndex < displayRecords.length}
				• {t(LIST.ROW_SELECTED, (windowOffset + selectedIndex + 1).toLocaleString(locale))}
			{:else if !isNavigation && currentCellRow >= 0 && currentCellCol >= 0}
				• {t(isCellEditing ? LIST.CELL_EDITING : LIST.CELL_SELECTED, String(windowOffset + currentCellRow + 1), String(currentCellCol + 1))}
			{/if}
		</span>
	</div>
</div>

<!-- The row menu (right-click, Shift+F10) -->
{#if rowMenu}
	<MenuPanel
		actions={rowMenuEntries}
		x={rowMenu.x}
		y={rowMenu.y}
		fit
		itemDisabled={rowMenuDisabled}
		onpick={runRowMenuEntry}
		onclose={closeRowMenu}
	/>
{/if}

<!-- Column header menu -->
{#if columnMenu}
	<ColumnHeaderMenu anchor={columnMenu.anchor} items={columnMenuItems(columnMenu.field)} onclose={() => (columnMenu = null)} />
{/if}

<!-- Modal Card -->
{#if modalOpen && modalCardPage}
	<ModalCardPage
		open={modalOpen}
		page={modalCardPage}
		bind:record={modalRecord}
		captions={modalCaptions}
		fieldTypes={modalFieldTypes}
		options={modalOptions}
		lookups={modalLookups}
		initialEditMode={modalInitialEditMode}
		saveBlocked={modalSaveBlocked}
		saveBlockedMessage={modalSaveBlockedMessage}
		onclose={closeModal}
		onaction={handleModalAction}
		onsave={handleModalSave}
		onclearerror={handleClearError}
		navigationQuery={cardNavigationQuery}
		flowFilters={apiFlowFilters(currentFlowFilters, page.page.flow_filter_fields, locale)}
		onnavigate={(rec) => {
			modalOriginalRecord = deepCopy(rec);
		}}
	/>
{/if}

<!-- Customize Columns Modal -->
{#if customizeModalOpen}
	<CustomizeFieldsModal
		open={customizeModalOpen}
		{page}
		{captions}
		customizations={columnCustomizations}
		mode="list"
		onclose={() => customizeModalOpen = false}
		onsave={handleSaveCustomizations}
	/>
{/if}

<!-- Confirm Modal -->
<ConfirmModal
	open={$confirm.open}
	title={$confirm.title}
	message={$confirm.message}
	confirmText={t(BTN.DELETE)}
	variant="danger"
	typeToConfirm={$confirm.typeToConfirm}
	typeHint={$confirm.typeHint}
	onconfirm={confirm.confirm}
	oncancel={confirm.cancel}
/>

<!-- Progress Modal (for codeunits with progress) -->
<ObjectRunner bind:this={fieldRunner} ondone={(refresh) => { if (refresh) void refreshAfterFieldFunction(); }} />

<ProgressModal
	open={progressModalOpen}
	title={progressTitle}
	message={progressMessage}
	progress={progressValue}
	error={progressError}
	errorDetails={progressErrorDetails}
	onCloseError={() => { progressModalOpen = false; progressError = ''; progressErrorDetails = null; }}
	confirmMode={progressConfirmMode}
	confirmMessage={progressConfirmMessage}
	onConfirmResponse={confirmResponseCallback}
	inputMode={progressInputMode}
	inputFields={progressInputFields}
	inputDataItems={progressInputDataItems}
	optionsCaption={progressOptionsCaption}
	printed={progressPrinted}
	defaultOutput={progressDefaultOutput}
	onInputResponse={inputResponseCallback}
/>

<!-- A page the running codeunit opened (RunModal): Enter / double-click picks in lookup mode -->
{#if runPage}
	{@const request = runPage}
	<Modal open={true} size="expanded">
		<div class="run-page">
			<PageFrames>
				<PageRenderer
					pageid={request.pageId}
					embedded={true}
					initialFilters={request.filters}
					initialSelect={request.select}
					lookupMode={request.lookupMode}
					initialFlowFilters={request.flowFilters}
					fixedFilters={request.fixedFilters}
					openParams={request.params}
					onclose={(action, key, _record, row) => {
						// respond first: {@const request} follows runPage, which is cleared next
						const respond = request.respond;
						respond(action === 'Cancel' ? null : { action, key: key ?? '', row: row ?? '' });
						runPage = null;
					}}
				/>
			</PageFrames>
		</div>
	</Modal>
{/if}

<!-- Codeunit Dialog Modal -->
{#if dialogOpen && dialogData}
	<Modal open={dialogOpen} onclose={closeDialog}>
		<div class="p-6">
			<div class="flex items-start gap-4">
				{#if dialogData.type === 'info'}
					<div class="shrink-0 w-10 h-10 rounded-full bg-blue-100 dark:bg-blue-900/30 flex items-center justify-center">
						<svg class="w-6 h-6 text-blue-600 dark:text-blue-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
						</svg>
					</div>
				{:else if dialogData.type === 'success'}
					<div class="shrink-0 w-10 h-10 rounded-full bg-green-100 dark:bg-green-900/30 flex items-center justify-center">
						<svg class="w-6 h-6 text-green-600 dark:text-green-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7" />
						</svg>
					</div>
				{:else if dialogData.type === 'warning'}
					<div class="shrink-0 w-10 h-10 rounded-full bg-yellow-100 dark:bg-yellow-900/30 flex items-center justify-center">
						<svg class="w-6 h-6 text-yellow-600 dark:text-yellow-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
						</svg>
					</div>
				{:else if dialogData.type === 'error'}
					<div class="shrink-0 w-10 h-10 rounded-full bg-red-100 dark:bg-red-900/30 flex items-center justify-center">
						<svg class="w-6 h-6 text-red-600 dark:text-red-400" fill="none" viewBox="0 0 24 24" stroke="currentColor">
							<path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12" />
						</svg>
					</div>
				{/if}
				<div class="flex-1">
					<h3 class="text-lg font-semibold text-gray-900 dark:text-white">{dialogData.title}</h3>
					<p class="mt-2 whitespace-pre-line text-gray-600 select-text [overflow-wrap:anywhere] dark:text-gray-300">{dialogData.message}</p>
				</div>
			</div>
			<div class="mt-6 flex justify-end">
				<button
					class="px-4 py-2 bg-blue-600 text-white rounded-md hover:bg-blue-700 focus:outline-hidden focus:ring-2 focus:ring-blue-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800"
					onclick={closeDialog}
				>
					{t(BTN.OK)}
				</button>
			</div>
		</div>
	</Modal>
{/if}

<style>
	@reference '../../../app.css';
	.list-page {
		@apply flex flex-col gap-4;
		height: calc(100vh - 180px); /* Account for menu, breadcrumb, padding */
	}

	/* Opened from a codeunit (RunModal): fills the modal */
	.list-page.embedded {
		height: 100%;
	}

	/* The list itself is not framed when it has the focus: the cursor row shows where it is */
	.list-page:focus,
	.list-page:focus-visible {
		outline: none;
	}

	/* A subpage inside a card: a part of the card, room for about ten lines */
	.list-page.subpage {
		height: 26rem;
		@apply gap-2;
	}

	/* The actions start at the grid's left edge and end at its right edge */
	.list-page :global(.page-header) {
		padding-left: 0;
	}

	.list-page :global(.page-header:not(.has-close)) {
		padding-right: 0;
	}

	.list-page :global(.header-title),
	.list-page :global(.header-subtitle) {
		padding-left: 0.625rem; /* the action buttons' own padding: their icons line up with the title */
	}

	/* … with a low action bar (no title) */
	.list-page.subpage :global(.page-header) {
		@apply py-1.5;
	}

	.list-content {
		@apply flex flex-1 gap-4;
		min-height: 0;
		overflow: hidden;
	}

	.table-container {
		overflow: auto;
		max-height: 100%;
		width: 100%;
	}

	.table {
		@apply w-full border border-gray-200 rounded-lg;
		border-collapse: separate;
		border-spacing: 0;
		background: transparent;
		table-layout: fixed;
	}

	:global(.dark) .table {
		@apply border-gray-700;
	}

	.table thead {
		@apply z-10;
	}

	.table tbody {
		background: transparent;
	}

	/* column header: light background with bold dark text (dark mode: dark header) */
	.table th {
		@apply px-4 py-3 text-left text-sm font-bold;
		background-color: rgb(var(--surface));
		color: rgb(var(--fg));
		border-right: 1px solid rgb(var(--gray-200));
		border-bottom: 1px solid rgb(var(--gray-300));
		position: sticky;
		top: 0;
		z-index: 10;
	}

	:global(.dark) .table th {
		background-color: rgb(var(--gray-800));
		color: rgb(var(--gray-50));
		border-right-color: rgba(255, 255, 255, 0.1);
		border-bottom-color: rgba(255, 255, 255, 0.2);
	}

	.table th:last-child {
		border-right: none;
	}

	/* Row number column styles */
	.row-number-header {
		width: 50px !important;
		min-width: 50px;
		max-width: 50px;
		text-align: center;
	}

	.row-number-cell {
		width: 50px;
		min-width: 50px;
		max-width: 50px;
		text-align: center;
		font-size: 0.75rem;
		color: rgb(var(--gray-500));
		border-right: 1px solid rgb(var(--gray-300));
		border-bottom: 1px solid rgb(var(--gray-300));
	}

	:global(.dark) .row-number-cell {
		color: white;
		background-color: rgb(30 30 30); /* gray-800 - matches normal columns */
		border-color: rgb(var(--gray-600)); /* gray-600 */
	}

	.resize-handle {
		position: absolute;
		right: -3px;
		top: 0;
		bottom: 0;
		width: 8px;
		cursor: col-resize;
		background: transparent;
		z-index: 20;
		border: none;
		padding: 0;
		margin: 0;
		outline: none;
	}

	.resize-handle:hover {
		background: rgb(var(--accent-500) / 0.5);
	}

	.resize-handle:active {
		background: rgb(var(--accent-500) / 0.8);
	}

	.th-content {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 4px;
	}

	/* Numbers (decimals, whole numbers) align right: the cells, their inputs and the caption */
	td.numeric,
	td.numeric :global(input:not([type='checkbox'])),
	.footer-value.numeric {
		text-align: right;
	}
	th.numeric .th-label {
		text-align: right;
		justify-content: flex-end;
	}

	.th-label {
		flex: 1;
		min-width: 0;
		color: inherit;
		overflow-wrap: anywhere; /* a long caption wraps, the menu button stays visible */
	}

	/* The caption sorts: looks like the caption, not like a button */
	.th-sort {
		display: flex;
		align-items: center;
		gap: 2px;
		padding: 0;
		font: inherit;
		font-weight: inherit;
		text-align: left;
		background: none;
		border: none;
		cursor: pointer;
	}

	.th-sort:hover span {
		text-decoration: underline;
	}

	th.drag-over {
		box-shadow: inset 3px 0 0 rgb(var(--accent-600));
	}

	:global(.dark) th.drag-over {
		box-shadow: inset 3px 0 0 rgb(var(--accent-400));
	}

	.th-content[draggable='true'] {
		cursor: grab;
	}

	.column-menu-btn {
		flex-shrink: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		background: none;
		border: none;
		padding: 2px;
		cursor: pointer;
		border-radius: 2px;
		opacity: 0.5;
		transition: opacity 0.15s;
	}

	.column-menu-btn:hover,
	.column-menu-btn.open {
		opacity: 1;
		background: rgba(0, 0, 0, 0.06);
	}

	:global(.dark) .column-menu-btn:hover,
	:global(.dark) .column-menu-btn.open {
		background: rgba(255, 255, 255, 0.1);
	}

	.sort-icon {
		width: 16px;
		height: 16px;
	}

	.sort-arrow {
		width: 14px;
		height: 14px;
		flex-shrink: 0;
	}

	.sort-icon-inactive {
		opacity: 0.4;
	}

	.table tbody tr {
		@apply border-b border-gray-200 hover:bg-blue-50 transition-colors;
	}

	:global(.dark) .table tbody tr {
		@apply border-gray-700 hover:bg-gray-700;
	}

	/* Zebra striping - alternating row colors, by position in the whole list (the
	   loaded window starts at any offset) */
	.table tbody tr.row-even {
		@apply bg-gray-50;
	}

	:global(.dark) .table tbody tr.row-even {
		@apply bg-gray-800/50;
	}

	.table tbody tr.row-odd {
		@apply bg-surface;
	}

	:global(.dark) .table tbody tr.row-odd {
		@apply bg-gray-900;
	}

	/* Selected rows: --row-selected (app.css; light: accent-100, dark: a neutral gray lighter
	   than the hover row, so many selected rows do not dominate the list) */
	.table tbody tr.selected {
		background-color: rgb(var(--row-selected)) !important;
	}

	.table tbody tr.selected:hover {
		background-color: rgb(var(--row-selected-hover)) !important;
	}

	:global(.dark) .table tbody tr.selected {
		color: rgb(var(--gray-50));
	}

	:global(.dark) .table tbody tr.selected td,
	:global(.dark) .table tbody tr.selected .read-cell-content {
		color: rgb(var(--gray-50)) !important;
	}

	/* The row selector before the first column (spreadsheet-like): a click or Left from the
	   first column puts the cursor there, the whole row is selected */
	.row-selector-header,
	.row-selector {
		width: 12px;
		min-width: 12px;
		max-width: 12px;
		padding: 0 !important;
	}

	.row-selector {
		border-right: 1px solid rgb(var(--gray-300));
		border-bottom: 1px solid rgb(var(--gray-300));
		background-color: rgb(var(--gray-100));
		cursor: pointer;
	}

	:global(.dark) .row-selector {
		background-color: rgb(var(--gray-800));
		border-color: rgb(var(--gray-600));
	}

	.table tbody tr.selected td.row-selector {
		background-color: rgb(var(--accent-200));
	}

	.table tbody tr td.row-selector.row-selector-cursor {
		background-color: rgb(var(--accent-600));
	}

	:global(.dark) .table tbody tr.selected td.row-selector {
		background-color: rgb(var(--gray-600));
	}

	:global(.dark) .table tbody tr td.row-selector.row-selector-cursor {
		background-color: rgb(var(--accent-400));
	}

	/* The cell cursor outside edit mode: the cell Ctrl+C copies */
	.table tbody tr td.cell-cursor {
		box-shadow: inset 0 0 0 2px rgb(var(--accent-600));
	}

	:global(.dark) .table tbody tr td.cell-cursor {
		box-shadow: inset 0 0 0 2px rgb(var(--accent-300));
	}

	/* Cursor row while several rows are selected (it may be selected or not) */
	.table tbody tr.cursor-row td:first-child {
		box-shadow: inset 3px 0 0 rgb(var(--accent-600));
	}

	:global(.dark) .table tbody tr.cursor-row td:first-child {
		box-shadow: inset 3px 0 0 rgb(var(--accent-400));
	}

	.table tbody tr.new-row {
		background-color: rgb(var(--accent-50)) !important;
	}

	:global(.dark) .table tbody tr.new-row {
		background-color: rgb(var(--accent-900)) !important; /* Dark teal background for new rows */
	}

	.table td {
		padding: var(--cell-py, 2px) 6px; /* density: app.css */
		font-size: 0.875rem;
		line-height: var(--cell-lh, 1.3);
		vertical-align: bottom;
	}

	.list-footer {
		display: flex;
		flex-wrap: wrap;
		gap: 0.25rem 2rem;
		padding: 0.5rem 1rem;
		border-top: 1px solid rgb(var(--gray-200));
	}
	:global(.dark) .list-footer {
		border-top-color: rgb(var(--gray-700));
	}
	.footer-field {
		display: flex;
		gap: 0.5rem;
		align-items: baseline;
		font-size: 0.875rem;
	}
	.footer-caption {
		color: rgb(var(--gray-600));
	}
	:global(.dark) .footer-caption {
		color: rgb(var(--gray-400));
	}
	.footer-value {
		min-width: 6rem;
		font-variant-numeric: tabular-nums;
	}
	.status-bar {
		@apply px-4 py-2 bg-gray-50 border-t border-gray-200 rounded-b-sm;
	}

	:global(.dark) .status-bar {
		background-color: rgb(var(--gray-800)); /* gray-800 */
		border-color: rgb(var(--gray-700)); /* gray-700 */
		color: rgb(var(--gray-300)); /* gray-300 */
	}

	.lookup-cell-wrapper {
		width: 100%;
	}

	.edit-cell-input {
		display: block !important;
		width: 100%;
		height: 1.3em !important;
		min-height: 0 !important;
		max-height: 1.3em !important;
		padding: 2px 6px !important;
		line-height: 1.3 !important;
		font-size: 0.875rem;
		background: transparent !important;
		border: 0 !important;
		outline: 0 !important;
		box-shadow: none !important;
		-webkit-appearance: none !important;
		-moz-appearance: none !important;
		appearance: none !important;
		margin: 0 !important;
		box-sizing: content-box !important;
	}

	.edit-cell-input:focus {
		outline: 0 !important;
		box-shadow: none !important;
		border: 0 !important;
		background: transparent !important;
	}

	:global(.dark) .edit-cell-input {
		background: transparent !important;
		color: white;
	}

	:global(.dark) .edit-cell-input:focus {
		background: transparent !important;
	}

	/* Set background on the td cells in edit mode and normal mode */
	tbody tr:not(.selected) td.p-0 {
		background: white;
	}

	:global(.dark) tbody tr:not(.selected) td.p-0 {
		background: rgb(var(--gray-900)); /* dark mode: list rows on the page background */
	}

	/* Selected rows - make td background transparent to show row highlight */
	tbody tr.selected td.p-0 {
		background: transparent;
	}

	/* Normal mode cell content - match edit mode input exactly */
	.read-cell-content {
		display: block;
		width: 100%;
		height: 1.3em;
		min-height: 1.3em;
		max-height: 1.3em;
		padding: 2px 6px;
		line-height: 1.3;
		font-size: 0.875rem;
		margin: 0;
		box-sizing: content-box;
		overflow: hidden;
	}

	/* Cell-selected state - same dimensions as read-cell-content with blue border */
	.cell-selected-content {
		display: block;
		width: auto; /* fill the cell; 100% plus padding would overflow into the next cell */
		height: 1.3em;
		min-height: 1.3em;
		max-height: 1.3em;
		padding: 2px 6px;
		line-height: 1.3;
		font-size: 0.875rem;
		margin: 0;
		box-sizing: content-box;
		overflow: hidden;
		outline: none;
	}

	.cell-selected-active {
		outline: 1px solid rgb(var(--accent-600) / 0.45); /* subtle accent frame */
		outline-offset: -1px; /* inset so it doesn't shift layout */
		background: rgb(var(--accent-50) / 0.6); /* faint accent highlight */
	}

	:global(.dark) .cell-selected-active {
		outline-color: rgb(var(--accent-500) / 0.5);
		background: rgb(var(--accent-500) / 0.06);
		color: white;
	}

	.cell-selected-lookup {
		display: flex;
		align-items: center;
		padding-right: 0;
	}

	.cell-selected-lookup-value {
		flex: 1;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.cell-selected-lookup-arrow {
		flex-shrink: 0;
		padding: 0 4px;
		font-size: 0.5rem;
		color: rgb(var(--gray-500));
		cursor: pointer;
		line-height: 1;
	}

	.cell-selected-lookup-arrow:hover {
		color: rgb(var(--accent-600));
	}

	:global(.dark) .cell-selected-lookup-arrow {
		color: rgb(var(--gray-400));
	}

	:global(.dark) .cell-selected-lookup-arrow:hover {
		color: rgb(var(--accent-400));
	}

	/* Primary key link - looks like a hyperlink */
	.primary-key-link {
		color: rgb(var(--accent-600));
		text-decoration: underline;
		background: none;
		border: none;
		padding: 0;
		font: inherit;
		cursor: pointer;
		text-align: inherit;
	}

	.primary-key-link:hover {
		color: rgb(var(--accent-700));
	}

	/* A drilldown (FlowField, amount): the link color without the underline */
	.primary-key-link.drilldown-link {
		text-decoration: none;
	}

	:global(.dark) .primary-key-link {
		color: rgb(var(--accent-400));
	}

	:global(.dark) .primary-key-link:hover {
		color: rgb(var(--accent-300));
	}

	/* Quick Search Styles */
	.search-container {
		@apply relative flex items-center;
		margin-left: 1rem;
	}

	.search-icon {
		@apply absolute left-3 w-4 h-4 text-gray-400 pointer-events-none;
	}

	:global(.dark) .search-icon {
		color: rgb(var(--gray-400));
	}

	.search-input {
		@apply pl-9 pr-8 py-1.5 text-sm rounded-md border border-gray-300;
		@apply bg-surface text-gray-900;
		@apply focus:outline-hidden focus:ring-2 focus:ring-blue-500 focus:border-blue-500;
		width: 200px;
		transition: width 0.2s ease;
	}

	.search-input:focus {
		width: 280px;
	}

	.search-input::placeholder {
		@apply text-gray-400;
	}

	:global(.dark) .search-input {
		background-color: rgb(var(--gray-700));
		border-color: rgb(var(--gray-600));
		color: white;
	}

	:global(.dark) .search-input::placeholder {
		color: rgb(var(--gray-400));
	}

	:global(.dark) .search-input:focus {
		border-color: rgb(var(--accent-500));
		box-shadow: 0 0 0 2px rgb(var(--accent-500) / 0.3);
	}

	.clear-search-btn {
		@apply absolute right-2 p-0.5 rounded-sm text-gray-400 hover:text-gray-600;
		@apply hover:bg-gray-100 transition-colors;
	}

	:global(.dark) .clear-search-btn {
		color: rgb(var(--gray-400));
	}

	:global(.dark) .clear-search-btn:hover {
		color: rgb(var(--gray-300));
		background-color: rgb(var(--gray-600));
	}

	/* Header save indicator (same as CardPage) */
	.save-state-container {
		@apply relative;
		width: 80px; /* Fixed width to accommodate "Saving..." text */
		height: 32px;
	}

	.saving-indicator,
	.saved-indicator {
		@apply flex items-center gap-2;
		@apply absolute inset-0;
		@apply opacity-0 transition-opacity duration-200;
		pointer-events: none;
	}

	.saving-indicator.visible,
	.saved-indicator.visible {
		@apply opacity-100;
		pointer-events: auto;
	}

	/* Trailing blank row (new-record affordance) */
	.placeholder-row {
		cursor: pointer;
	}

	/* A subpage's blank rows below its lines: plain, never highlighted */
	.table tbody tr.filler-row,
	.table tbody tr.filler-row:hover {
		@apply bg-surface;
	}

	:global(.dark) .table tbody tr.filler-row,
	:global(.dark) .table tbody tr.filler-row:hover {
		@apply bg-gray-900;
	}

	.filler-row.startable {
		cursor: pointer;
	}

	/* Value in the selected cell looks like selected text: --text-sel-* (app.css; blue in
	   light mode, grey in dark mode). Typing replaces it; F2 puts the cursor at the end. */
	.cell-selected-text {
		background-color: rgb(var(--text-sel-bg));
		color: rgb(var(--text-sel-fg));
	}

	/* Text selected inside a cell being edited: same colors */
	.edit-cell-input::selection {
		background-color: rgb(var(--text-sel-bg));
		color: rgb(var(--text-sel-fg));
	}

	/* A page opened from a codeunit (RunModal) */
	.run-page {
		height: 75vh;
		display: flex;
		flex-direction: column;
	}
</style>
