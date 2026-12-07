import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { segments } from '../search/api.ts';
import { relativeTime } from '../notes/time.ts';
import { flatRows, moveActive, paletteGroups, templateGroups, titleSegments, type Command, type PaletteNote, type Row } from './palette.ts';
import type { TemplateList } from '../templates/api.ts';
import { Icon } from '../ui/icons';
import './palette.css';

/** ⌘K palette (docs/design/ui-refresh-storyboard.md, frame 1): find a note, create one, or run a command. */
export function CommandPalette({ open, onClose, offline, loadRecents, runSearch, commands, suggested, openNote, createNote, seeAll, canCreate, loadTemplates, newFromTemplate, startersOffer, openStarters, canAddStarters, startStep }: {
  open: boolean;
  onClose: () => void;
  offline: boolean;
  loadRecents: () => Promise<PaletteNote[]>;
  runSearch: (query: string, signal: AbortSignal) => Promise<PaletteNote[]>;
  commands: Command[];
  suggested: Command[];
  openNote: (note: PaletteNote) => void;
  createNote: (title: string) => void;
  seeAll: (query: string) => void;
  canCreate: boolean;
  /** "New from template" (D4): the second step lists these; the typed text becomes the new note's title. */
  loadTemplates: () => Promise<TemplateList>;
  newFromTemplate: (template: { id: string; title: string }, title: string) => void;
  /** Opens the first-use starter offer when there is no Templates note; false when it is not offered. */
  startersOffer: () => boolean;
  openStarters: (list: TemplateList) => void;
  canAddStarters: boolean;
  startStep?: 'templates' | null;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const restore = useRef<HTMLElement | null>(null);
  const listId = useId();
  const [query, setQuery] = useState('');
  const [recents, setRecents] = useState<PaletteNote[]>([]);
  const [results, setResults] = useState<PaletteNote[]>([]);
  const [resultsFor, setResultsFor] = useState('');
  const [searching, setSearching] = useState(false);
  const [error, setError] = useState('');
  const [active, setActive] = useState(0);
  const [step, setStep] = useState<'templates' | null>(null);
  const [tpl, setTpl] = useState<TemplateList | null>(null);
  const [tplError, setTplError] = useState('');

  useLayoutEffect(() => {
    const d = dialog.current;
    if (!d) return;
    if (open && !d.open) {
      restore.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      setQuery(''); setResults([]); setResultsFor(''); setError(''); setActive(0); setStep(null); setTpl(null); setTplError('');
      d.showModal();
      input.current?.focus();
      if (startStep === 'templates') enterStep();
    } else if (!open && d.open) d.close();
  }, [open]);
  useEffect(() => {
    if (!open) return;
    let live = true;
    loadRecents().then(list => { if (live) setRecents(list); }, () => { if (live) setRecents([]); });
    return () => { live = false; };
  }, [open, loadRecents]);
  useEffect(() => {
    if (!open) return;
    const q = query.trim();
    if (!q || step) { setResults([]); setResultsFor(''); setSearching(false); setError(''); return; }
    const controller = new AbortController();
    setSearching(true);
    const timer = setTimeout(() => {
      runSearch(q, controller.signal).then(r => { setResults(r); setResultsFor(q); setError(''); }, e => {
        if (!controller.signal.aborted) { setResults([]); setResultsFor(q); setError(e instanceof Error ? e.message : 'Search is unavailable.'); }
      }).finally(() => { if (!controller.signal.aborted) setSearching(false); });
    }, 150);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [query, open, runSearch, step]);

  const shown = resultsFor === query.trim() ? results : [];
  const groups = useMemo(() => step ? templateGroups(tpl?.items ?? [], canAddStarters && !!tpl) : paletteGroups(query, recents, shown, commands, suggested, { canCreate, seeAll: !offline }), [query, recents, shown, commands, suggested, canCreate, offline, step, tpl, canAddStarters]);
  const rows = flatRows(groups);
  useEffect(() => { setActive(a => (a >= rows.length ? Math.max(0, rows.length - 1) : a)); }, [rows.length]);
  useEffect(() => { setActive(0); }, [query]);
  useEffect(() => {
    document.getElementById(`${listId}-${active}`)?.scrollIntoView?.({ block: 'nearest' });
  }, [active, listId]);

  const close = (returnFocus = true) => {
    onClose();
    if (returnFocus) setTimeout(() => restore.current?.focus?.({ preventScroll: true }), 0);
  };
  const enterStep = () => {
    setStep('templates'); setQuery(''); setTpl(null); setTplError(''); setActive(0);
    loadTemplates().then(l => {
      if (l.templatesId === null && startersOffer()) { close(false); return; }
      setTpl(l);
    }, e => setTplError(e instanceof Error ? e.message : 'Could not load templates.'));
  };
  const choose = (row: Row | undefined) => {
    if (!row) return;
    if (row.kind === 'command' && row.command.opensStep) { enterStep(); return; }
    close(false);
    if (row.kind === 'template') newFromTemplate({ id: row.id, title: row.title }, query.trim());
    else if (row.kind === 'starters') { if (tpl) openStarters(tpl); }
    else if (row.kind === 'note') openNote(row.note);
    else if (row.kind === 'create') createNote(row.title);
    else if (row.kind === 'command') row.command.run();
    else seeAll(query.trim());
  };
  let index = -1;
  const q = query.trim();
  return <dialog ref={dialog} className="palette" aria-label="Search and commands"
    onCancel={e => { e.preventDefault(); if (step) { setStep(null); setQuery(''); setActive(0); } else close(); }}
    onClick={e => { if (e.target === dialog.current) close(); }}>
    <div className="palette-panel">
      <input ref={input} className="palette-input" role="combobox" aria-expanded="true" aria-controls={listId} aria-autocomplete="list"
        aria-activedescendant={rows.length ? `${listId}-${active}` : undefined}
        placeholder={step ? 'Type a title for the new note, then choose a template' : 'Search notes or type a command'} value={query} maxLength={500} autoComplete="off" spellCheck={false}
        onChange={e => setQuery(e.target.value)}
        onKeyDown={e => {
          if (e.nativeEvent.isComposing) return;
          if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); setActive(a => moveActive(a, e.key === 'ArrowDown' ? 1 : -1, rows.length)); }
          else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && q && !offline && !step) { e.preventDefault(); close(false); seeAll(q); }
          else if (e.key === 'Enter') { e.preventDefault(); choose(rows[active]); }
        }} />
      {offline && <p className="palette-note" role="status">Offline · searching this device</p>}
      <div id={listId} role="listbox" aria-label="Results" className="palette-list">
        {groups.map(group => <div key={group.label} role="group" aria-labelledby={`${listId}-g-${group.label}`}>
          <div id={`${listId}-g-${group.label}`} className="palette-group" role="presentation">{group.label}</div>
          {group.rows.map(row => {
            const i = ++index;
            return <div key={row.key} id={`${listId}-${i}`} role="option" aria-selected={i === active} className={'palette-row' + (i === active ? ' active' : '')}
              onMouseMove={() => { if (i !== active) setActive(i); }} onMouseDown={e => e.preventDefault()} onClick={() => choose(row)}>
              {row.kind === 'note' ? <>
                <span className="palette-icon" aria-hidden="true">{row.note.icon || <Icon name="page" />}</span>
                <span className="palette-text">
                  <span className="palette-title">{titleSegments(row.note.title || 'Untitled', q).map((s, k) => s.hit ? <b key={k}>{s.text}</b> : <span key={k}>{s.text}</span>)}
                    {row.note.ownerName && <span className="palette-meta"> · shared by {row.note.ownerName}</span>}</span>
                  {row.note.snippet && <span className="palette-snippet">{segments(row.note.snippet).map((s, k) => s.hit ? <mark key={k}>{s.text}</mark> : <span key={k}>{s.text}</span>)}</span>}
                </span>
                {!q && row.note.updatedAt && <span className="palette-meta palette-right">{relativeTime(row.note.updatedAt)}</span>}
              </> : row.kind === 'create' ? <>
                <span className="palette-icon" aria-hidden="true">＋</span>
                <span className="palette-text"><span className="palette-title">New note “{row.title}”</span></span>
              </> : row.kind === 'command' ? <>
                <span className="palette-icon" aria-hidden="true">›</span>
                <span className="palette-text"><span className="palette-title">{row.command.label}</span></span>
                {row.command.shortcut && <kbd className="palette-right">{row.command.shortcut}</kbd>}
              </> : row.kind === 'template' ? <>
                <span className="palette-icon" aria-hidden="true">⎘</span>
                <span className="palette-text"><span className="palette-title">{row.title}</span></span>
              </> : row.kind === 'starters' ? <>
                <span className="palette-icon" aria-hidden="true">＋</span>
                <span className="palette-text"><span className="palette-title">Add starter templates</span></span>
              </> : <>
                <span className="palette-icon" aria-hidden="true">⌕</span>
                <span className="palette-text"><span className="palette-title">See all results for “{q}”</span></span>
                <kbd className="palette-right">⌘↵</kbd>
              </>}
            </div>;
          })}
        </div>)}
        {step && tplError && <p className="palette-note" role="alert">{tplError}</p>}
        {step && !tplError && !tpl && <p className="palette-note" role="status">Loading templates…</p>}
        {step && tpl && !tpl.items.length && <p className="palette-note" role="status">No templates yet. Add notes under Templates, or add the starter set.</p>}
        {step && tpl && !!tpl.items.length && <p className="sr-only" role="status">{tpl.items.length} templates</p>}
        {!step && q && !searching && resultsFor === q && !shown.length && !error && <p className="palette-note" role="status">No notes match “{q}”.</p>}
        {!step && q && searching && <p className="palette-note" role="status">Searching…</p>}
        {!step && error && <p className="palette-note" role="alert">{error}</p>}
      </div>
      <p className="palette-footer" aria-hidden="true">↑↓ to move · ↵ to open{offline ? '' : ' · ⌘↵ open in search'} · esc to close</p>
    </div>
  </dialog>;
}
