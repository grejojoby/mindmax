import { useEffect, useState } from 'react';
import { toasts, type Toast } from './toast.ts';
import './toasts.css';

/** One polite live region for short confirmations; each toast leaves after 6 seconds, or 10 with Undo. */
export function Toasts() {
  const [list, setList] = useState<Toast[]>([]);
  const [error, setError] = useState('');
  useEffect(() => toasts.subscribe(setList), []);
  useEffect(() => {
    const timers = list.map(t => setTimeout(() => toasts.dismiss(t.id), Math.max(0, t.at + (t.undo ? 10000 : 6000) - Date.now())));
    return () => timers.forEach(clearTimeout);
  }, [list]);
  useEffect(() => { if (!error) return; const t = setTimeout(() => setError(''), 6000); return () => clearTimeout(t); }, [error]);
  return <div className="toasts" role="status" aria-live="polite">
    {list.map(t => <div key={t.id} className="toast">
      <span>{t.text}</span>
      {t.undo && <button type="button" className="toast-undo" onClick={() => void toasts.undo(t.id).catch(() => setError('Could not undo. Try again from the note.'))}>Undo</button>}
      <button type="button" className="toast-close" aria-label="Dismiss" onClick={() => toasts.dismiss(t.id)}>✕</button>
    </div>)}
    {error && <div className="toast toast-error">{error}</div>}
  </div>;
}
