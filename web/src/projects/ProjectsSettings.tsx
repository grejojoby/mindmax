import { useEffect, useState } from "react";
import "../meetings/meetings.css";
import "./projects.css";
import { cleanName, createProject, deletePreview, deleteProject, grantProject, listGrants, listProjects, projectError, projectTree, revokeGrant, updateProject, type DeletePreview, type Grantee, type Project } from "./api";
import { sharesApi, type Contact } from "../sharing/api";
import type { CachedProject } from "../offline/device-store";

/** Offline (P7.5, storyboard §7): projects saved on this device, and changes that wait to sync. */
export type LocalProjects = {
  projects: CachedProject[];
  waiting: ReadonlySet<string>;
  create: (name: string) => Promise<void>;
  update: (projectId: string, change: { name?: string; archived?: boolean }) => Promise<void>;
};

const changedText = "This project changed elsewhere. Reload and try again.";

/** Settings → Projects (docs/design/projects-storyboard.md §2–3). */
export function ProjectsSettings({ offline = false, onChanged, local }: { offline?: boolean; onChanged: () => void; local?: LocalProjects }) {
  const [projects, setProjects] = useState<Project[] | null>(null),
    [error, setError] = useState(""),
    [notice, setNotice] = useState(""),
    [name, setName] = useState(""),
    [busy, setBusy] = useState(false),
    [renaming, setRenaming] = useState<{ id: string; name: string } | null>(null),
    [deleting, setDeleting] = useState<{ preview: DeletePreview; contents: "" | "unassign" | "trash"; subprojects: "" | "lift" | "delete" } | null>(null),
    [inside, setInside] = useState(""),
    // Sharing a project read-only (storyboard §6).
    [sharing, setSharing] = useState<{ id: string; people: Grantee[]; contacts: Contact[]; person: string } | null>(null),
    [exporting, setExporting] = useState<string | null>(null);

  async function reload() {
    if (offline) return;
    try { setProjects(await listProjects()); setError(""); }
    catch (e) { setError(projectError(e, "Could not load projects. Try again.")); }
  }
  useEffect(() => { if (!offline) void reload(); }, [offline]);

  async function run(action: () => Promise<string | void>) {
    if (busy) return;
    setBusy(true); setError(""); setNotice("");
    try {
      const message = await action();
      if (message) setNotice(message);
      await reload();
      onChanged();
    } catch (e) {
      const status = (e as { status?: number })?.status;
      setError(status === 409 && (e as { data?: { code?: string } }).data?.code === "changed" ? changedText : projectError(e, "That did not work. Try again."));
      if (status === 404 || status === 409) await reload();
    } finally { setBusy(false); }
  }

  // Offline, the list comes from the device; note counts are unknown there (-1).
  const queued = offline && !!local;
  const list: Project[] | null = offline
    ? (local ? local.projects.map(p => ({ id: p.id, name: p.name, archived: p.archived, revision: p.revision ?? 1, noteCount: -1, createdAt: "", updatedAt: "" })) : null)
    : projects;
  // Nested projects: rows follow the tree, each indented under its parent.
  const active = projectTree(list?.filter(p => !p.archived) ?? []);
  const archived = projectTree(list?.filter(p => p.archived) ?? []);
  const childCount = (id: string) => (list ?? []).filter(p => p.parentId === id).length;
  const change = (p: Project, c: { name?: string; archived?: boolean }) => queued ? local!.update(p.id, c) : updateProject(p, c).then(() => {});
  const row = (p: Project & { depth?: number }) => (
    <li key={p.id} className="pj-row" style={p.depth ? { paddingLeft: Math.min(p.depth, 5) * 18 } : undefined}>
      {renaming?.id === p.id ? (
        <form className="pj-rename" onSubmit={e => {
          e.preventDefault();
          const next = cleanName(renaming.name);
          if (!next) { setError("Give the project a name of up to 200 characters."); return; }
          void run(async () => { await change(p, { name: next }); setRenaming(null); });
        }}>
          <label><span className="sh-sr">New name for {p.name}</span>
            <input type="text" value={renaming.name} maxLength={200} autoFocus onChange={e => setRenaming({ id: p.id, name: e.target.value })} /></label>
          <button type="submit" className="primary" disabled={busy}>Save</button>
          <button type="button" className="secondary" onClick={() => setRenaming(null)}>Cancel</button>
        </form>
      ) : (
        <div className="pj-line">
          <span className="pj-name">{p.name}</span>
          <span className="mt-status">{local?.waiting.has(p.id) ? "Waiting to sync" : p.noteCount < 0 ? "" : p.noteCount === 1 ? "1 note" : `${p.noteCount} notes`}</span>
          <span className="pj-actions">
            {!p.archived && <button type="button" className="secondary" disabled={busy || (offline && !queued)} onClick={() => setRenaming({ id: p.id, name: p.name })}>Rename</button>}
            <button type="button" className="secondary" disabled={busy || (offline && !queued)} onClick={() => void run(async () => { await change(p, { archived: !p.archived }); })}>{p.archived ? "Restore" : "Archive"}</button>
            {!p.archived && <button type="button" className="secondary" disabled={busy || offline} title={offline ? "Needs a connection" : undefined} onClick={() => void run(async () => {
              const [people, contacts] = await Promise.all([listGrants(p.id), sharesApi().directory()]);
              setSharing({ id: p.id, people, contacts, person: "" });
            })}>Share…</button>}
            <button type="button" className="secondary" disabled={busy || offline} title={offline ? "Needs a connection" : undefined} aria-expanded={exporting === p.id} onClick={() => setExporting(exporting === p.id ? null : p.id)}>Export…</button>
            <button type="button" className="secondary" disabled={busy || offline} title={offline ? "Needs a connection" : undefined} onClick={() => void run(async () => { setDeleting({ preview: await deletePreview(p.id), contents: "", subprojects: "" }); })}>Delete…</button>
          </span>
        </div>
      )}
      {exporting === p.id && !offline && (
        <div className="pj-delete" role="group" aria-label={`Export ${p.name}`}>
          <p><strong>Export “{p.name}”.</strong> Only this project's notes, with their sub-notes, files and meetings. Meeting audio is not included.</p>
          <div className="mt-actions">
            <button type="button" className="primary" onClick={() => window.location.assign(`/api/v1/exports/native?project=${p.id}`)}>Complete archive</button>
            <button type="button" className="secondary" onClick={() => window.location.assign(`/api/v1/exports/markdown?project=${p.id}`)}>Markdown zip</button>
            <button type="button" className="secondary" onClick={() => setExporting(null)}>Done</button>
          </div>
          <p className="mt-hint">Restore a complete archive with Settings → Import and “A new project”.</p>
        </div>
      )}
      {sharing?.id === p.id && (
        <div className="pj-delete" role="group" aria-label={`Share ${p.name}`}>
          <p><strong>Share “{p.name}” read-only.</strong> They can read every note in this project, including notes added later, with their sub-notes and files. They cannot edit.</p>
          {sharing.contacts.length === 0 ? <p className="mt-hint">No one else has an account here yet. The administrator can add people in Settings → People.</p> : <div className="mt-actions">
            <label className="sh-sr" htmlFor={`pj-person-${p.id}`}>Person</label>
            <select id={`pj-person-${p.id}`} value={sharing.person} onChange={e => setSharing({ ...sharing, person: e.target.value })}>
              <option value="">Choose a person…</option>
              {sharing.contacts.filter(c => !sharing.people.some(g => g.id === c.id)).map(c => <option key={c.id} value={c.id}>{c.name} ({c.email})</option>)}
            </select>
            <button type="button" className="primary" disabled={busy || !sharing.person} onClick={() => void run(async () => {
              const people = await grantProject(p.id, sharing.person);
              setSharing({ ...sharing, people, person: "" });
              return `Shared “${p.name}” with ${people.find(g => g.id === sharing.person)?.name ?? "them"}.`;
            })}>Share</button>
          </div>}
          {sharing.people.length === 0 ? <p className="mt-hint">Not shared.</p> : <ul className="pj-titles">{sharing.people.map(g => <li key={g.shareId}>
            {g.name} ({g.email}) <button type="button" className="secondary" disabled={busy} onClick={() => void run(async () => {
              await revokeGrant(p.id, g.shareId);
              setSharing({ ...sharing, people: sharing.people.filter(x => x.shareId !== g.shareId) });
              return `${g.name} can no longer read “${p.name}”.`;
            })}>Stop sharing</button>
          </li>)}</ul>}
          <div className="mt-actions"><button type="button" className="secondary" onClick={() => setSharing(null)}>Done</button></div>
        </div>
      )}
      {deleting?.preview.project.id === p.id && (
        <div className="pj-delete" role="group" aria-label={`Delete ${p.name}`}>
          <p><strong>Delete “{p.name}”?</strong> It holds {deleting.preview.project.noteCount === 1 ? "1 note" : `${deleting.preview.project.noteCount} notes`}
            {deleting.preview.meetingNotes ? ` (${deleting.preview.meetingNotes} with meetings)` : ""}.</p>
          {deleting.preview.titles.length > 0 && <ul className="pj-titles">{deleting.preview.titles.map((t, i) => <li key={i}>{t || "Untitled"}</li>)}</ul>}
          {childCount(p.id) > 0 && <fieldset className="mt-fieldset">
            <legend>What happens to its {childCount(p.id) === 1 ? "sub-project" : `${childCount(p.id)} sub-projects`}</legend>
            <label className="mt-check"><input type="radio" name={`pj-sub-${p.id}`} checked={deleting.subprojects === "lift"} onChange={() => setDeleting({ ...deleting, subprojects: "lift" })} /> Move them up a level</label>
            <label className="mt-check"><input type="radio" name={`pj-sub-${p.id}`} checked={deleting.subprojects === "delete"} onChange={() => setDeleting({ ...deleting, subprojects: "delete" })} /> Delete them too (the choice below applies to their notes)</label>
          </fieldset>}
          <fieldset className="mt-fieldset">
            <legend>What happens to its notes</legend>
            <label className="mt-check"><input type="radio" name={`pj-del-${p.id}`} checked={deleting.contents === "unassign"} onChange={() => setDeleting({ ...deleting, contents: "unassign" })} /> Keep the notes (they move to No project)</label>
            <label className="mt-check"><input type="radio" name={`pj-del-${p.id}`} checked={deleting.contents === "trash"} onChange={() => setDeleting({ ...deleting, contents: "trash" })} /> Move the notes to Trash</label>
          </fieldset>
          <div className="mt-actions">
            <button type="button" className="primary" disabled={busy || !deleting.contents || (childCount(p.id) > 0 && !deleting.subprojects)} onClick={() => {
              const contents = deleting.contents;
              if (!contents) return;
              void run(async () => {
                const n = await deleteProject(deleting.preview.project, contents, deleting.subprojects || undefined);
                setDeleting(null);
                return contents === "trash" ? `Deleted “${p.name}”. ${n === 1 ? "1 note" : `${n} notes`} moved to the Trash.` : `Deleted “${p.name}”. Its notes are now in No project.`;
              });
            }}>Delete project</button>
            <button type="button" className="secondary" onClick={() => setDeleting(null)}>Cancel</button>
          </div>
        </div>
      )}
    </li>
  );

  return (
    <div className="mt pj">
      <h2 id="pj-title" tabIndex={-1}>Projects</h2>
      <p className="mt-hint">Each project is a section in the sidebar. Drag a note onto it, or use ＋ there to start a note or meeting in it. Sub-notes stay with their top-level note.</p>
      {offline && <p role="status">{queued ? "Offline: new projects, renames and archiving wait on this device and sync when you reconnect. Sharing and deleting need a connection." : "Managing projects needs a connection."}</p>}
      <form className="pj-new" onSubmit={e => {
        e.preventDefault();
        const next = cleanName(name);
        if (!next) { setError("Give the project a name of up to 200 characters."); return; }
        void run(async () => {
          if (queued) { await local!.create(next); setName(""); return `Created “${next}”. It will sync when you reconnect.`; }
          await createProject(crypto.randomUUID(), next, inside || null); setName(""); return `Created “${next}”.`;
        });
      }}>
        <label><span className="sh-sr">New project</span><input type="text" value={name} maxLength={200} placeholder="Project name" onChange={e => setName(e.target.value)} disabled={offline && !queued} /></label>
        {!offline && active.length > 0 && <label className="pj-inside"><span className="sh-sr">Inside</span>
          <select value={inside} onChange={e => setInside(e.target.value)} aria-label="Inside project">
            <option value="">Top level</option>
            {active.filter(p => p.depth < 5).map(p => <option key={p.id} value={p.id}>{"\u2003".repeat(p.depth) + "in " + p.name}</option>)}
          </select></label>}
        <button type="submit" className="primary" disabled={busy || (offline && !queued) || !name.trim()}>Create</button>
      </form>
      {error && <p role="alert">{error}</p>}
      {notice && <p role="status">{notice}</p>}
      {list && !list.length && <p className="mt-hint">No projects yet.</p>}
      {active.length > 0 && <ul className="pj-list" aria-label="Projects">{active.map(row)}</ul>}
      {archived.length > 0 && <><h3>Archived</h3><ul className="pj-list" aria-label="Archived projects">{archived.map(row)}</ul></>}
    </div>
  );
}
