import { useEffect, useState } from "react";
import { navigationDetail } from "../notes/navigation-api";
import { assignProject, projectError, type Project } from "./api";

/** Move to project (docs/design/projects-storyboard.md §4): shown for a saved top-level note. Sub-notes follow their
 * top-level note, so they get no control. */
export function NoteProject({ noteId, projects, refresh, disabled, onChanged, onError }: {
  noteId: string; projects: Project[]; refresh: number; disabled: boolean;
  onChanged: () => void; onError: (message: string) => void;
}) {
  const [state, setState] = useState<{ topLevel: boolean; projectId: string | null } | null>(null),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let active = true;
    navigationDetail(noteId).then(d => { if (active) setState({ topLevel: d.item.parentId === null, projectId: d.item.projectId ?? null }); }).catch(() => { if (active) setState(null); });
    return () => { active = false; };
  }, [noteId, refresh]);
  if (!state?.topLevel) return null;
  const current = state.projectId ? projects.find(p => p.id === state.projectId) : undefined;
  return (
    <label className="note-project-move">
      <span>Project</span>
      <select value={state.projectId ?? ""} disabled={disabled || busy} onChange={e => {
        const next = e.target.value || null;
        setBusy(true);
        assignProject(noteId, next)
          .then(() => { setState({ topLevel: true, projectId: next }); onChanged(); })
          .catch(err => onError(projectError(err, "Could not move the note to that project. Try again.")))
          .finally(() => setBusy(false));
      }}>
        <option value="">No project</option>
        {projects.filter(p => !p.archived).map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
        {current?.archived && <option value={current.id} disabled>{current.name} (archived)</option>}
        {state.projectId && !current && <option value={state.projectId} disabled>Unknown project</option>}
      </select>
    </label>
  );
}
