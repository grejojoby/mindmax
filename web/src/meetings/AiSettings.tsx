import { useEffect, useState } from 'react';
import { ApiError, budgetValue, type MeetingsApi, type Settings } from './api.ts';
import { RETENTION_CHOICES } from './format.ts';

type Form = { baseUrl: string; transcriptionModel: string; summaryModel: string; language: string; consentAudio: boolean; consentText: boolean;
  embeddingModel: string; consentEmbeddings: boolean; consentAsk: boolean; budgetAudioMinutes: string; budgetTextRequests: string; budgetEmbeddingChars: string; audioRetentionDays: number | null };
const str = (n: number | null) => n === null ? '' : String(n);
const toForm = (s: Settings): Form => ({ baseUrl: s.baseUrl, transcriptionModel: s.transcriptionModel, summaryModel: s.summaryModel, language: s.language, consentAudio: s.consentAudio, consentText: s.consentText,
  embeddingModel: s.embeddingModel, consentEmbeddings: s.consentEmbeddings, consentAsk: s.consentAsk, budgetAudioMinutes: str(s.budgetAudioMinutes), budgetTextRequests: str(s.budgetTextRequests), budgetEmbeddingChars: str(s.budgetEmbeddingChars), audioRetentionDays: s.audioRetentionDays });
const usageLine = (u: Settings['usage'][number]) => {
  const used = u.capability === 'audio' ? `${Math.ceil(u.units / 60)} min` : u.capability === 'text' ? `${u.units} requests` : `${u.units.toLocaleString()} characters`;
  const cap = u.budget === null ? 'no limit' : u.capability === 'audio' ? `${Math.round(u.budget / 60)} min` : u.capability === 'text' ? `${u.budget} requests` : `${u.budget.toLocaleString()} characters`;
  return `${{ audio: 'Audio', text: 'Transcript text', embedding: 'Embeddings' }[u.capability]}: ${used} of ${cap}`;
};

export function AiSettings({ api, onChanged }: { api: MeetingsApi; onChanged?: (s: Settings) => void }) {
  const [settings, setSettings] = useState<Settings | null>(null);
  const [form, setForm] = useState<Form | null>(null);
  const [key, setKey] = useState('');
  const [replacing, setReplacing] = useState(false);
  const [error, setError] = useState('');
  const [status, setStatus] = useState('');
  const [busy, setBusy] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError('');
    api.settings(controller.signal).then(s => { setSettings(s); setForm(toForm(s)); }, e => { if (!controller.signal.aborted) setError(e instanceof Error ? e.message : 'Could not load AI settings.'); });
    return () => controller.abort();
  }, [api, attempt]);

  if (!settings || !form) return <div className="mt"><h1>AI settings</h1>{error ? <><p role="alert" className="mt-alert">{error}</p><div className="mt-actions"><button className="secondary" onClick={() => setAttempt(a => a + 1)}>Retry</button></div></> : <p role="status">Loading AI settings…</p>}</div>;

  const showKeyInput = !settings.keyConfigured || replacing;
  async function save(extra: { apiKey?: string; clearApiKey?: boolean } = {}) {
    if (!form) return;
    setBusy(true); setError(''); setStatus('');
    const budgets = { budgetAudioMinutes: budgetValue(form.budgetAudioMinutes), budgetTextRequests: budgetValue(form.budgetTextRequests), budgetEmbeddingChars: budgetValue(form.budgetEmbeddingChars) };
    if (Object.values(budgets).some(b => b === undefined)) { setError('Budgets are whole numbers; leave one empty for no limit.'); setBusy(false); return; }
    try {
      const saved = await api.saveSettings({ ...form, ...budgets as { budgetAudioMinutes: number | null; budgetTextRequests: number | null; budgetEmbeddingChars: number | null }, ...extra });
      setSettings(saved); setForm(toForm(saved)); setKey(''); setReplacing(false);
      setStatus(extra.clearApiKey ? 'Key removed.' : 'Settings saved.');
      onChanged?.(saved);
    } catch (e) { setError(e instanceof ApiError || e instanceof Error ? e.message : 'Could not save.'); }
    finally { setBusy(false); }
  }
  const set = <K extends keyof Form>(name: K, value: Form[K]) => setForm(f => f && { ...f, [name]: value });

  return <div className="mt">
    <h1>AI settings</h1>
    <p className="mt-hint">Meeting transcripts and minutes are made by a provider you configure. Nothing is sent until you turn on the matching permission below.</p>
    {!settings.audioToolAvailable && <p role="alert" className="mt-alert">This server cannot decode audio (ffmpeg was not found), so transcripts cannot be prepared here. Recordings are still saved.</p>}
    <form onSubmit={e => { e.preventDefault(); void save(showKeyInput && key ? { apiKey: key } : {}); }}>
      <label htmlFor="ai-base">Provider address</label>
      <input id="ai-base" type="url" required value={form.baseUrl} onChange={e => set('baseUrl', e.target.value)} autoComplete="off" />
      <p className="mt-hint">FastRouter by default. https is required, except for localhost.</p>

      <label htmlFor="ai-key">API key</label>
      {settings.keyConfigured && !replacing ? <div className="mt-actions">
        <span role="status">Key saved. It is stored encrypted on the server and is never shown again.</span>
        <button type="button" className="secondary" disabled={busy} onClick={() => setReplacing(true)}>Replace key</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => { if (window.confirm('Remove the saved key? Meetings cannot be sent to the provider until you add one.')) void save({ clearApiKey: true }); }}>Remove key</button>
      </div> : <>
        <input id="ai-key" type="password" value={key} onChange={e => setKey(e.target.value)} autoComplete="off" spellCheck={false} disabled={!settings.encryptionAvailable} aria-describedby="ai-key-hint" />
        <p id="ai-key-hint" className="mt-hint">{settings.encryptionAvailable ? 'Stored encrypted on the server. Your browser never receives it again.' : 'This server has no encryption secret, so a key cannot be saved. Set MINDMAX_SECRET_KEY and restart Mindmax.'}</p>
        {replacing && <div className="mt-actions"><button type="button" className="secondary" onClick={() => { setReplacing(false); setKey(''); }}>Keep the saved key</button></div>}
      </>}

      <label htmlFor="ai-tmodel">Transcription model</label>
      <input id="ai-tmodel" type="text" required value={form.transcriptionModel} onChange={e => set('transcriptionModel', e.target.value)} autoComplete="off" spellCheck={false} />
      {settings.transcriptionModelRetires && form.transcriptionModel === settings.transcriptionModel && <div role="alert" className="mt-alert">
        <p>{settings.transcriptionModel} stops working on {new Date(settings.transcriptionModelRetires + 'T00:00:00Z').toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric', timeZone: 'UTC' })}; the provider is retiring it. Switch to openai/gpt-transcribe, then save.</p>
        <div className="mt-actions"><button type="button" className="secondary" onClick={() => set('transcriptionModel', 'openai/gpt-transcribe')}>Use openai/gpt-transcribe</button></div>
      </div>}
      <label htmlFor="ai-smodel">Summary model</label>
      <input id="ai-smodel" type="text" value={form.summaryModel} onChange={e => set('summaryModel', e.target.value)} autoComplete="off" spellCheck={false} aria-describedby="ai-smodel-hint" />
      <p id="ai-smodel-hint" className="mt-hint">Required for minutes. Use an explicit model ID; automatic routing is not allowed. Model availability changes.</p>
      <label htmlFor="ai-lang">Transcript language</label>
      <input id="ai-lang" type="text" value={form.language === 'auto' ? '' : form.language} placeholder="Auto" maxLength={2} onChange={e => set('language', e.target.value.toLowerCase() || 'auto')} autoComplete="off" aria-describedby="ai-lang-hint" />
      <p id="ai-lang-hint" className="mt-hint">Leave empty for Auto (the provider decides per audio slice), or enter a two-letter code such as en or hi. Mixed Hindi and English within one slice is not yet measured.</p>

      <h2>What may be sent</h2>
      <label className="mt-check"><input type="checkbox" checked={form.consentAudio} onChange={e => set('consentAudio', e.target.checked)} />
        <span>Send audio to the provider (needed for transcripts)</span></label>
      <label className="mt-check"><input type="checkbox" checked={form.consentText} onChange={e => set('consentText', e.target.checked)} />
        <span>Send transcript text to the provider (needed for minutes). This does not allow sending audio.</span></label>
      <label className="mt-check"><input type="checkbox" checked={form.consentEmbeddings} onChange={e => set('consentEmbeddings', e.target.checked)} />
        <span>Send note text, and the queries you search by meaning, to the provider to build embeddings for meaning-based search. This does not allow sending audio or transcripts for minutes.</span></label>
      <label className="mt-check"><input type="checkbox" checked={form.consentAsk} onChange={e => set('consentAsk', e.target.checked)} />
        <span>Send the notes you tick, and your question, to the summary model when you use Ask AI. Nothing is sent until you press Ask.</span></label>
      <p className="mt-hint">All are off by default. Each permission covers only its own kind of data, and Mindmax never falls back to another provider or model. Mindmax does not verify the provider's routing or data retention; check them with your provider.</p>
      <label htmlFor="ai-emodel">Embedding model</label>
      <input id="ai-emodel" type="text" value={form.embeddingModel} onChange={e => set('embeddingModel', e.target.value)} autoComplete="off" spellCheck={false} placeholder="Not set" />

      <h2>Monthly budgets</h2>
      <p className="mt-hint">What may be sent each calendar month (UTC). When a budget is used up, nothing more is sent until next month; the audio and notes are kept. Leave a field empty for no limit; 0 sends nothing.</p>
      <label htmlFor="ai-b-audio">Audio minutes</label>
      <input id="ai-b-audio" type="text" inputMode="numeric" value={form.budgetAudioMinutes} onChange={e => set('budgetAudioMinutes', e.target.value)} placeholder="No limit" />
      <label htmlFor="ai-b-text">Transcript text requests (minutes)</label>
      <input id="ai-b-text" type="text" inputMode="numeric" value={form.budgetTextRequests} onChange={e => set('budgetTextRequests', e.target.value)} placeholder="No limit" />
      <label htmlFor="ai-b-emb">Embedding characters</label>
      <input id="ai-b-emb" type="text" inputMode="numeric" value={form.budgetEmbeddingChars} onChange={e => set('budgetEmbeddingChars', e.target.value)} placeholder="No limit" />
      {settings.usage.length > 0 && <ul className="mt-hint" aria-label="Usage this month">{settings.usage.map(u => <li key={u.capability}>{usageLine(u)}</li>)}</ul>}
      <p className="mt-hint">Usage counts what was sent, including requests that then failed and retries.</p>

      <h2>Meeting audio</h2>
      <label htmlFor="ai-retention">Keep meeting audio after the transcript is ready</label>
      <select id="ai-retention" value={form.audioRetentionDays === null ? 'forever' : String(form.audioRetentionDays)} aria-describedby="ai-retention-hint"
        onChange={e => set('audioRetentionDays', e.target.value === 'forever' ? null : Number(e.target.value))}>
        {RETENTION_CHOICES.map(c => <option key={String(c.days)} value={c.days === null ? 'forever' : String(c.days)}>{c.label}</option>)}
        {form.audioRetentionDays !== null && !RETENTION_CHOICES.some(c => c.days === form.audioRetentionDays) && <option value={String(form.audioRetentionDays)}>{form.audioRetentionDays} days</option>}
      </select>
      <p id="ai-retention-hint" className="mt-hint">Transcripts and minutes are kept until you delete the meeting. Audio recorded in the Mac app stays on that Mac.</p>

      {error && <p role="alert" className="mt-alert">{error}</p>}
      <div className="mt-actions"><button type="submit" className="primary" disabled={busy}>{busy ? 'Saving…' : 'Save settings'}</button></div>
      <p role="status">{status}</p>
    </form>
  </div>;
}
