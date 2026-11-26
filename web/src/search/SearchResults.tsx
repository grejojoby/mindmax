import { segments, type SearchResult } from './api.ts';
import './search.css';

/** The results of a search (docs/design/search-storyboard.md). */
export function SearchResults({ query, results, loading, error, offline, open }: {
  query: string; results: SearchResult[]; loading: boolean; error: string; offline: boolean;
  open: (r: SearchResult) => void;
}) {
  return <div className="sr">
    <h1 className="sr-title">Search</h1>
    <p role="status" className="sr-status">{loading ? 'Searching…' : error ? '' : query.trim() ? `${results.length === 30 ? '30+' : results.length} ${results.length === 1 ? 'result' : 'results'}${offline ? ' in notes saved on this device' : ''}` : 'Type to search your notes and notes shared with you.'}</p>
    {error && <p role="alert" className="sr-error">{error}</p>}
    <ol className="sr-list">
      {results.map(r => <li key={(r.shareId ?? '') + r.noteId}>
        <button type="button" className="sr-item" onClick={() => open(r)}>
          <span className="sr-note">{r.title || 'Untitled'}{r.ownerName && <span className="sr-shared"> · shared by {r.ownerName}</span>}</span>
          <span className="sr-snippet">{segments(r.snippet).map((s, i) => s.hit ? <mark key={i}>{s.text}</mark> : <span key={i}>{s.text}</span>)}</span>
        </button>
      </li>)}
    </ol>
  </div>;
}
