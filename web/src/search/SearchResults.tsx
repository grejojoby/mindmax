import { segments, type Meaning, type SearchResult } from './api.ts';
import { AskPanel } from '../answers/AskPanel';
import './search.css';

/** The results of a search (docs/design/search-storyboard.md). */
export function SearchResults({ query, results, loading, error, offline, open, meaning, searchByMeaning, scope }: {
  query: string; results: SearchResult[]; loading: boolean; error: string; offline: boolean;
  open: (r: SearchResult) => void;
  meaning?: Meaning; searchByMeaning?: () => void;
  // P7.4: the project this search is limited to, and how to search everywhere instead.
  scope?: { label: string; clear: () => void };
}) {
  const openSource = (s: { noteId: string; shareId?: string; title: string }) => open({ noteId: s.noteId, shareId: s.shareId, title: s.title, snippet: '', updatedAt: '', ownerName: results.find(r => r.noteId === s.noteId)?.ownerName });
  return <div className="sr">
    <h1 className="sr-title">Search</h1>
    <p role="status" className="sr-status">{loading ? 'Searching…' : error ? '' : query.trim() ? `${results.length === 30 ? '30+' : results.length} ${results.length === 1 ? 'result' : 'results'}${offline ? ' in notes saved on this device' : ''}` : 'Type to search your notes and notes shared with you.'}</p>
    {scope && !offline && <p className="sr-scope"><span>{scope.label}</span><button type="button" className="sr-meaning" onClick={scope.clear}>Search everywhere</button></p>}
    {error && <p role="alert" className="sr-error">{error}</p>}
    {!offline && query.trim() && searchByMeaning && !meaning && <p className="sr-meaning-row"><button type="button" className="sr-meaning" onClick={searchByMeaning} disabled={loading}>Also search by meaning</button> <span className="sr-hint">Finds related notes in other words or languages. Sends your query to the embedding provider.</span></p>}
    {meaning && meaning.status !== 'used' && <p role="status" className="sr-hint">{meaning.reason}</p>}
    {meaning?.status === 'used' && <p role="status" className="sr-hint">Including notes related by meaning.</p>}
    {!offline && !loading && <AskPanel query={query} results={results} openSource={openSource} />}
    <ol className="sr-list">
      {results.map(r => <li key={(r.shareId ?? '') + r.noteId}>
        <button type="button" className="sr-item" onClick={() => open(r)}>
          <span className="sr-note">{r.title || 'Untitled'}{r.ownerName && <span className="sr-shared"> · shared by {r.ownerName}</span>}{typeof r.file === 'string' && r.file && <span className="sr-shared"> · in the file {r.file}</span>}</span>
          {r.match === 'meaning' ? <span className="sr-badge">Related by meaning</span> : r.snippet && <span className="sr-snippet">{segments(r.snippet).map((s, i) => s.hit ? <mark key={i}>{s.text}</mark> : <span key={i}>{s.text}</span>)}</span>}
          {r.sources?.slice(0, 1).map(s => <span key={s.chunkIndex} className="sr-source">“{s.text.replace(/^[^\n]*\n/, '')}”</span>)}
        </button>
      </li>)}
    </ol>
  </div>;
}
