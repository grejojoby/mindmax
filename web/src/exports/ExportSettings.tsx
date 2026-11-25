import '../meetings/meetings.css';

/** Settings → Export (docs/design/export-storyboard.md): one zip of every note, as Markdown. */
export function ExportSettings({ offline = false }: { offline?: boolean }) {
  return (
    <div className="mt">
      <h2 id="ex-title">Export notes</h2>
      <p className="mt-hint">Download every note as Markdown in a zip. Nested notes become folders, files sit beside their note, and links between notes keep working. A manifest lists each note and file with a checksum. Notes in the trash are not included.</p>
      <p className="mt-hint" id="ex-native">The complete archive keeps everything Mindmax stores, as JSON: each note with its saved history, each meeting's transcript and minutes, and every file. Meeting audio is not included. Restore it with Import.</p>
      {offline && <p role="status">Exporting needs a connection.</p>}
      <div className="mt-actions">
        <button type="button" className="primary" disabled={offline} aria-describedby="ex-title" onClick={() => window.location.assign('/api/v1/exports/markdown')}>Download Markdown zip</button>
        <button type="button" className="secondary" disabled={offline} aria-describedby="ex-native" onClick={() => window.location.assign('/api/v1/exports/native')}>Download complete archive</button>
      </div>
    </div>
  );
}
