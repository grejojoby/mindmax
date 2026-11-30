import { useEffect, useState } from 'react';
import { ApiError, budgetValue, type MeetingsApi, type SarvamMode, type Settings } from './api.ts';
import { RETENTION_CHOICES } from './format.ts';

type Form = { baseUrl: string; transcriptionModel: string; summaryModel: string; language: string; consentAudio: boolean; consentText: boolean;
  embeddingModel: string; consentEmbeddings: boolean; consentAsk: boolean; consentAgents: boolean; budgetAudioMinutes: string; budgetTextRequests: string; budgetEmbeddingChars: string; audioRetentionDays: number | null;
  speechProvider: 'fastrouter' | 'sarvam'; sarvamModel: string; sarvamMode: SarvamMode; textProvider: 'router' | 'anthropic'; anthropicModel: string };
const SARVAM_MODES: { value: SarvamMode; label: string }[] = [
  { value: 'transcribe', label: 'Original language and script' }, { value: 'codemix', label: 'Code-mixed (Hinglish as spoken)' },
  { value: 'translit', label: 'Roman script' }, { value: 'verbatim', label: 'Word for word, with fillers' },
];
const str = (n: number | null) => n === null ? '' : String(n);
const toForm = (s: Settings): Form => ({ baseUrl: s.baseUrl, transcriptionModel: s.transcriptionModel, summaryModel: s.summaryModel, language: s.language, consentAudio: s.consentAudio, consentText: s.consentText,
  embeddingModel: s.embeddingModel, consentEmbeddings: s.consentEmbeddings, consentAsk: s.consentAsk, consentAgents: s.consentAgents, budgetAudioMinutes: str(s.budgetAudioMinutes), budgetTextRequests: str(s.budgetTextRequests), budgetEmbeddingChars: str(s.budgetEmbeddingChars), audioRetentionDays: s.audioRetentionDays,
  speechProvider: s.speechProvider, sarvamModel: s.sarvamModel, sarvamMode: s.sarvamMode, textProvider: s.textProvider, anthropicModel: s.anthropicModel });
/** P5.4–P5.6: subscription sign-ins Mindmax cannot offer until the provider approves them. Shown, never built. */
const SUBSCRIPTIONS: { name: string; status: string; detail: string; link: string }[] = [
  { name: 'ChatGPT plan (Sign in with ChatGPT)', status: 'Needs OpenAI approval',
    detail: 'OpenAI offers plan sign-in to selected apps only. A private app has to apply first; until OpenAI approves Mindmax, use an API key above.',
    link: 'https://openai.com/form/sign-in-with-chatgpt-interest/' },
  { name: 'Claude plan (Pro, Max, Team)', status: 'Not allowed without Anthropic approval',
    detail: 'Anthropic does not let other apps offer claude.ai sign-in or plan limits unless it has approved them. Use a Claude API key instead.',
    link: 'https://code.claude.com/docs/en/agent-sdk/overview' },
  { name: 'Cursor plan', status: 'Needs written confirmation from Cursor',
    detail: 'Cursor has not confirmed that its SDK may be built into another product. Mindmax waits for that before connecting.',
    link: 'https://cursor.com/docs/sdk/typescript' },
];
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
  const [sarvamKey, setSarvamKey] = useState('');
  const [replacingSarvam, setReplacingSarvam] = useState(false);
  const [claudeKey, setClaudeKey] = useState('');
  const [replacingClaude, setReplacingClaude] = useState(false);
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

  if (!settings || !form) return <div className="mt"><h2>AI settings</h2>{error ? <><p role="alert" className="mt-alert">{error}</p><div className="mt-actions"><button className="secondary" onClick={() => setAttempt(a => a + 1)}>Retry</button></div></> : <p role="status">Loading AI settings…</p>}</div>;

  const showKeyInput = !settings.keyConfigured || replacing;
  const showSarvamInput = !settings.sarvamKeyConfigured || replacingSarvam;
  const showClaudeInput = !settings.anthropicKeyConfigured || replacingClaude;
  async function save(extra: { apiKey?: string; clearApiKey?: boolean; sarvamApiKey?: string; clearSarvamApiKey?: boolean; anthropicApiKey?: string; clearAnthropicApiKey?: boolean } = {}) {
    if (!form) return;
    setBusy(true); setError(''); setStatus('');
    const budgets = { budgetAudioMinutes: budgetValue(form.budgetAudioMinutes), budgetTextRequests: budgetValue(form.budgetTextRequests), budgetEmbeddingChars: budgetValue(form.budgetEmbeddingChars) };
    if (Object.values(budgets).some(b => b === undefined)) { setError('Budgets are whole numbers; leave one empty for no limit.'); setBusy(false); return; }
    try {
      const saved = await api.saveSettings({ ...form, ...budgets as { budgetAudioMinutes: number | null; budgetTextRequests: number | null; budgetEmbeddingChars: number | null }, ...extra });
      setSettings(saved); setForm(toForm(saved)); setKey(''); setReplacing(false); setSarvamKey(''); setReplacingSarvam(false); setClaudeKey(''); setReplacingClaude(false);
      setStatus(extra.clearApiKey || extra.clearSarvamApiKey || extra.clearAnthropicApiKey ? 'Key removed.' : 'Settings saved.');
      onChanged?.(saved);
    } catch (e) { setError(e instanceof ApiError || e instanceof Error ? e.message : 'Could not save.'); }
    finally { setBusy(false); }
  }
  const set = <K extends keyof Form>(name: K, value: Form[K]) => setForm(f => f && { ...f, [name]: value });

  return <div className="mt">
    <h2>AI settings</h2>
    <p className="mt-hint">Meeting transcripts and minutes are made by a provider you configure. Nothing is sent until you turn on the matching permission below.</p>
    {!settings.audioToolAvailable && <p role="alert" className="mt-alert">This server cannot decode audio (ffmpeg was not found), so transcripts cannot be prepared here. Recordings are still saved.</p>}
    <form onSubmit={e => { e.preventDefault(); void save({ ...(showKeyInput && key ? { apiKey: key } : {}), ...(showSarvamInput && sarvamKey ? { sarvamApiKey: sarvamKey } : {}), ...(showClaudeInput && claudeKey ? { anthropicApiKey: claudeKey } : {}) }); }}>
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
      <input id="ai-tmodel" type="text" required list="ai-tmodels" value={form.transcriptionModel} onChange={e => set('transcriptionModel', e.target.value)} autoComplete="off" spellCheck={false} />
      <datalist id="ai-tmodels"><option value="openai/gpt-transcribe" /><option value="sarvam/saaras:v3" /></datalist>
      <p className="mt-hint">{form.transcriptionModel.toLowerCase().startsWith('sarvam/')
        ? 'Sarvam through this FastRouter key: good for Hindi and Hinglish; text only (no speaker labels), sent in pieces of about 25 seconds. For speaker labels, use the Sarvam provider with a Sarvam key.'
        : 'For example openai/gpt-transcribe, or sarvam/saaras:v3 for Sarvam through FastRouter.'}</p>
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

      <h2>Transcription</h2>
      <fieldset className="mt-fieldset"><legend>Transcribe with</legend>
        <label className="mt-check"><input type="radio" name="ai-speech" checked={form.speechProvider === 'fastrouter'} onChange={() => set('speechProvider', 'fastrouter')} />
          <span>FastRouter (text only: no speaker names, times are estimated)</span></label>
        <label className="mt-check"><input type="radio" name="ai-speech" checked={form.speechProvider === 'sarvam'} onChange={() => set('speechProvider', 'sarvam')} />
          <span>Sarvam (separates speakers and returns times)</span></label>
      </fieldset>
      {form.speechProvider === 'sarvam' && <>
        <label htmlFor="ai-skey">Sarvam API key</label>
        {settings.sarvamKeyConfigured && !replacingSarvam ? <div className="mt-actions">
          <span role="status">Sarvam key saved. It is stored encrypted on the server and is never shown again.</span>
          <button type="button" className="secondary" disabled={busy} onClick={() => setReplacingSarvam(true)}>Replace key</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => { if (window.confirm('Remove the saved Sarvam key? Meetings cannot be transcribed with Sarvam until you add one.')) void save({ clearSarvamApiKey: true }); }}>Remove key</button>
        </div> : <>
          <input id="ai-skey" type="password" value={sarvamKey} onChange={e => setSarvamKey(e.target.value)} autoComplete="off" spellCheck={false} disabled={!settings.encryptionAvailable} />
          {replacingSarvam && <div className="mt-actions"><button type="button" className="secondary" onClick={() => { setReplacingSarvam(false); setSarvamKey(''); }}>Keep the saved key</button></div>}
        </>}
        <label htmlFor="ai-smodel2">Sarvam model</label>
        <input id="ai-smodel2" type="text" value={form.sarvamModel} onChange={e => set('sarvamModel', e.target.value)} autoComplete="off" spellCheck={false} />
        <label htmlFor="ai-smode">Output</label>
        <select id="ai-smode" value={form.sarvamMode} onChange={e => set('sarvamMode', e.target.value as SarvamMode)}>
          {SARVAM_MODES.map(m => <option key={m.value} value={m.value}>{m.label}</option>)}
        </select>
        <p className="mt-hint">Sarvam receives the whole recording as one file. Speakers are labelled Speaker 1, Speaker 2…; Sarvam does not know their names. Minutes still use the summary model above.</p>
      </>}

      <h2>Minutes, Ask AI and agents</h2>
      <fieldset className="mt-fieldset"><legend>Write with</legend>
        <label className="mt-check"><input type="radio" name="ai-text" checked={form.textProvider === 'router'} onChange={() => set('textProvider', 'router')} />
          <span>The provider above, with the summary model</span></label>
        <label className="mt-check"><input type="radio" name="ai-text" checked={form.textProvider === 'anthropic'} onChange={() => set('textProvider', 'anthropic')} />
          <span>Claude API (an Anthropic Console API key)</span></label>
      </fieldset>
      {form.textProvider === 'anthropic' && <>
        <label htmlFor="ai-ckey">Claude API key</label>
        {settings.anthropicKeyConfigured && !replacingClaude ? <div className="mt-actions">
          <span role="status">Claude key saved. It is stored encrypted on the server and is never shown again.</span>
          <button type="button" className="secondary" disabled={busy} onClick={() => setReplacingClaude(true)}>Replace key</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => { if (window.confirm('Remove the saved Claude API key? Minutes, Ask AI and agents cannot use Claude until you add one.')) void save({ clearAnthropicApiKey: true }); }}>Remove key</button>
        </div> : <>
          <input id="ai-ckey" type="password" value={claudeKey} onChange={e => setClaudeKey(e.target.value)} autoComplete="off" spellCheck={false} disabled={!settings.encryptionAvailable} />
          {replacingClaude && <div className="mt-actions"><button type="button" className="secondary" onClick={() => { setReplacingClaude(false); setClaudeKey(''); }}>Keep the saved key</button></div>}
        </>}
        <label htmlFor="ai-cmodel">Claude model</label>
        <input id="ai-cmodel" type="text" value={form.anthropicModel} onChange={e => set('anthropicModel', e.target.value)} autoComplete="off" spellCheck={false} aria-describedby="ai-cmodel-hint" />
        <p id="ai-cmodel-hint" className="mt-hint">For example claude-sonnet-5-5, claude-opus-5-5 or claude-haiku-5-5. Requests go to api.anthropic.com and are billed to your Anthropic Console account, not to a Claude subscription. Transcription and embeddings still use the provider above.</p>
      </>}

      <h2>What may be sent</h2>
      <label className="mt-check"><input type="checkbox" checked={form.consentAudio} onChange={e => set('consentAudio', e.target.checked)} />
        <span>Send audio to the speech provider (needed for transcripts)</span></label>
      <label className="mt-check"><input type="checkbox" checked={form.consentText} onChange={e => set('consentText', e.target.checked)} />
        <span>Send transcript text to the provider (needed for minutes). This does not allow sending audio.</span></label>
      <label className="mt-check"><input type="checkbox" checked={form.consentEmbeddings} onChange={e => set('consentEmbeddings', e.target.checked)} />
        <span>Send note text, and the queries you search by meaning, to the provider to build embeddings for meaning-based search. This does not allow sending audio or transcripts for minutes.</span></label>
      <label className="mt-check"><input type="checkbox" checked={form.consentAsk} onChange={e => set('consentAsk', e.target.checked)} />
        <span>Send the notes you tick, and your question, to the model chosen above (summary model or Claude) when you use Ask AI. Nothing is sent until you press Ask.</span></label>
      <label className="mt-check"><input type="checkbox" checked={form.consentAgents} onChange={e => set('consentAgents', e.target.checked)} />
        <span>Let agents send your request, and the notes they search and read, to the model chosen above (summary model or Claude). Agents only propose changes; nothing changes until you apply them.</span></label>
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

      <h2>Subscriptions</h2>
      <p className="mt-hint">Using a ChatGPT, Claude or Cursor subscription instead of an API key needs each provider's approval. Mindmax does not offer these sign-ins until it has that approval.</p>
      <ul className="mt-subs" aria-label="Subscription sign-ins">
        {SUBSCRIPTIONS.map(s => <li key={s.name}><strong>{s.name}</strong> — {s.status}. <span className="mt-hint">{s.detail} <a href={s.link} target="_blank" rel="noreferrer noopener">Details</a></span></li>)}
      </ul>

      {error && <p role="alert" className="mt-alert">{error}</p>}
      <div className="mt-actions"><button type="submit" className="primary" disabled={busy}>{busy ? 'Saving…' : 'Save settings'}</button></div>
      <p role="status">{status}</p>
    </form>
  </div>;
}
