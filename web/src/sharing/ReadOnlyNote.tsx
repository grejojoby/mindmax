import { useEffect } from 'react';
import { EditorContent, useEditor } from '@tiptap/react';
import type { JSONContent } from '@tiptap/core';
import { buildExtensions, noteLinkTarget } from '../notes/editor-extensions';

/** Renders a note's stored document read-only. Links to other notes call openNote. */
export function ReadOnlyNote({ content, openNote }: { content: JSONContent; openNote: (id: string) => void }) {
  const editor = useEditor({ extensions: buildExtensions(), content, editable: false, immediatelyRender: true });
  useEffect(() => { if (editor && !editor.isDestroyed) editor.commands.setContent(content, { emitUpdate: false }); }, [editor, content]);
  return <div className="shared-note" onClick={e => {
    const a = (e.target as HTMLElement).closest('a');
    const id = a ? noteLinkTarget(a.getAttribute('href') ?? '') : null;
    if (id) { e.preventDefault(); openNote(id); }
    else if (a) { e.preventDefault(); window.open(a.href, '_blank', 'noopener,noreferrer'); }
  }}><EditorContent editor={editor} /></div>;
}
