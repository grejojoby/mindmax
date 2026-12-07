import { useEffect, useState } from 'react';
import type { TemplateItem, TemplateList } from './api.ts';
import { journalTemplateKey, readSetting, writeSetting } from './templates.ts';

/** Settings ▸ General: the template a new journal day starts from (this device). A missing template means a blank day. */
export function JournalTemplateSetting({ userId, workspaceId, load }: { userId: string; workspaceId: string; load: () => Promise<TemplateList> }) {
  const key = journalTemplateKey(userId, workspaceId);
  const [value, setValue] = useState(() => readSetting(key) ?? '');
  const [items, setItems] = useState<TemplateItem[] | null>(null);
  useEffect(() => { let live = true; load().then(l => { if (live) setItems(l.items); }, () => { if (live) setItems(null); }); return () => { live = false; }; }, [load]);
  const missing = !!value && items !== null && !items.some(i => i.id === value);
  return <section className="settings-section" aria-labelledby="journal-template-title">
    <h2 id="journal-template-title">Journal template</h2>
    <label className="settings-field">New days start from
      <select value={value} onChange={e => { setValue(e.target.value); writeSetting(key, e.target.value || null); }}>
        <option value="">A blank note</option>
        {(items ?? []).map(i => <option key={i.id} value={i.id}>{i.title}</option>)}
        {missing && <option value={value}>(missing template)</option>}
      </select>
    </label>
    {missing && <p className="settings-hint" role="status">The chosen template is missing. New days start blank until you choose another.</p>}
    <p className="settings-hint">Remembered on this device. {'{{date}}'} and {'{{title}}'} become the day’s date.</p>
  </section>;
}
