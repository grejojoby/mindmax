import { useEffect, useRef, useState } from 'react';
import type { TemplateItem, TemplateList } from './api.ts';
import './templates.css';

/** The /template list: templates filtered by typing; Esc closes. No Templates note yet hands over to the starter offer. */
export function TemplatePicker({ open, load, onPick, onClose, onNone, onStarters }: {
  open: boolean; load: () => Promise<TemplateList>; onPick: (item: TemplateItem) => void; onClose: () => void;
  /** Called when there is no Templates note; true when the starter offer took over. */
  onNone: () => boolean; onStarters?: (list: TemplateList) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [data, setData] = useState<TemplateList | null>(null);
  const [error, setError] = useState('');
  const [filter, setFilter] = useState('');
  useEffect(() => {
    const d = dialog.current;
    if (!d) return;
    if (!open) { if (d.open) d.close(); return; }
    setData(null); setError(''); setFilter('');
    if (!d.open) d.showModal();
    let live = true;
    load().then(l => { if (!live) return; if (l.templatesId === null && onNone()) onClose(); else setData(l); },
      e => { if (live) setError(e instanceof Error ? e.message : 'Could not load templates.'); });
    return () => { live = false; };
  }, [open]);
  const list = data?.items ?? null;
  const shown = (list ?? []).filter(t => t.title.toLocaleLowerCase().includes(filter.trim().toLocaleLowerCase()));
  return <dialog ref={dialog} className="tpl-dialog" aria-label="Insert a template" onCancel={e => { e.preventDefault(); onClose(); }}>
    <input className="tpl-filter" aria-label="Filter templates" placeholder="Filter templates" value={filter} onChange={e => setFilter(e.target.value)} />
    {error && <p role="alert">{error}</p>}
    {!error && list === null && <p role="status">Loading templates…</p>}
    {list && !list.length && <p role="status">No templates yet. Add notes under Templates, or add the starter set.</p>}
    {list && !!list.length && <p className="sr-only" role="status">{shown.length} templates</p>}
    <ul className="tpl-list" role="listbox" aria-label="Templates">{shown.map(t => <li key={t.id} role="presentation"><button type="button" role="option" aria-selected="false" onClick={() => { onClose(); onPick(t); }}>{t.title}</button></li>)}</ul>
    <div className="tpl-actions">{onStarters && data && <button type="button" onClick={() => { onClose(); onStarters(data); }}>Add starter templates</button>}<button type="button" onClick={onClose}>Close</button></div>
  </dialog>;
}
