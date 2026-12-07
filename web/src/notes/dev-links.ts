import { Extension } from '@tiptap/core';
import type { Node as PMNode } from '@tiptap/pm/model';
import { Plugin, PluginKey, TextSelection } from '@tiptap/pm/state';
import { Decoration, DecorationSet, type EditorView } from '@tiptap/pm/view';

// Short chips for development links (D12, storyboard approved 7 December 2026). Pattern matching on the address only:
// no request is made and nothing is stored. A chip is a decoration over a link whose text is its own address.

export type DevLink = {
  kind: 'mr' | 'issue' | 'commit' | 'task';
  /** The chip text, for example `payments!482`. */
  text: string;
  /** What the link is, for the accessible name, for example `Merge request 482 in payments`. */
  label: string;
};

const GLYPH: Record<DevLink['kind'], string> = { mr: '!', issue: '#', commit: '@', task: 'CU' };
const NUMBER = /^[1-9]\d{0,17}$/;
const SHA = /^[0-9a-f]{7,40}$/i;
const CLICKUP_ID = /^[a-z0-9]{5,12}$/i;
const CLICKUP_CUSTOM = /^[a-z][a-z0-9]{0,9}-\d{1,9}$/i;

const decode = (s: string) => { try { return decodeURIComponent(s); } catch { return s; } };

/** The chip for an address, or null when it is not a recognised GitHub (github.com), GitLab (any host) or ClickUp link. */
export function devLink(href: string): DevLink | null {
  let url: URL;
  try { url = new URL(href); } catch { return null; }
  if ((url.protocol !== 'https:' && url.protocol !== 'http:') || url.username || url.password) return null;
  const path = url.pathname.replace(/\/$/, '');
  const segs = path === '' ? [] : path.split('/').slice(1);
  if (segs.some(s => s === '')) return null;
  const host = url.hostname;

  if (host === 'github.com') {
    if (url.port || segs.length < 4 || segs.length > 5) return null;
    const [, rawRepo, what, id, tab] = segs;
    const repo = decode(rawRepo);
    if (what === 'commit') return segs.length === 4 && SHA.test(id) ? { kind: 'commit', text: id.slice(0, 7), label: `Commit ${id.slice(0, 7)} in ${repo}` } : null;
    if (!NUMBER.test(id)) return null;
    if (what === 'pull' && (tab === undefined || tab === 'files' || tab === 'commits')) return { kind: 'mr', text: `${repo}#${id}`, label: `Pull request ${id} in ${repo}` };
    if (what === 'issues' && tab === undefined) return { kind: 'issue', text: `${repo}#${id}`, label: `Issue ${id} in ${repo}` };
    return null;
  }

  if (host === 'app.clickup.com') {
    if (url.port) return null;
    if (segs[0] === 't' && segs.length === 2 && CLICKUP_ID.test(segs[1])) return { kind: 'task', text: `CU-${segs[1]}`, label: `ClickUp task ${segs[1]}` };
    if (segs.length === 3 && /^\d+$/.test(segs[0]) && segs[1] === 't' && CLICKUP_ID.test(segs[2])) return { kind: 'task', text: `CU-${segs[2]}`, label: `ClickUp task ${segs[2]}` };
    if (segs.length === 3 && segs[0] === 't' && /^\d+$/.test(segs[1]) && CLICKUP_CUSTOM.test(segs[2])) return { kind: 'task', text: segs[2], label: `ClickUp task ${segs[2]}` };
    return null;
  }

  // GitLab, on any host: recognised by the `/-/` marker, with the group and project before it.
  const dash = segs.indexOf('-');
  if (dash < 2) return null;
  const repo = decode(segs[dash - 1]);
  const [what, id, ...rest] = segs.slice(dash + 1);
  if (what === 'merge_requests' && NUMBER.test(id ?? '') && (rest.length === 0 || (rest.length === 1 && (rest[0] === 'diffs' || rest[0] === 'commits')))) {
    return { kind: 'mr', text: `${repo}!${id}`, label: `Merge request ${id} in ${repo}` };
  }
  if (what === 'issues' && NUMBER.test(id ?? '') && rest.length === 0) return { kind: 'issue', text: `${repo}#${id}`, label: `Issue ${id} in ${repo}` };
  if ((what === 'commit' || what === 'commits') && SHA.test(id ?? '') && rest.length === 0) return { kind: 'commit', text: id.slice(0, 7), label: `Commit ${id.slice(0, 7)} in ${repo}` };
  return null;
};

export type DevLinkRun = { from: number; to: number; href: string; chip: DevLink };

/** Links in the document whose text is exactly their own address and that match a pattern above. */
export function devLinkRuns(doc: PMNode): DevLinkRun[] {
  const runs: DevLinkRun[] = [];
  doc.descendants((block, pos) => {
    if (!block.isTextblock) return true;
    let run: { from: number; to: number; href: string; text: string } | null = null;
    const flush = () => {
      if (run && run.text === run.href) {
        const chip = devLink(run.href);
        if (chip) runs.push({ from: run.from, to: run.to, href: run.href, chip });
      }
      run = null;
    };
    block.forEach((child, offset) => {
      const href = child.isText ? child.marks.find(m => m.type.name === 'link')?.attrs.href : undefined;
      const from = pos + 1 + offset;
      if (typeof href !== 'string') { flush(); return; }
      if (run && run.href === href) { run.to = from + child.nodeSize; run.text += child.text ?? ''; return; }
      flush();
      run = { from, to: from + child.nodeSize, href, text: child.text ?? '' };
    });
    flush();
    return false;
  });
  return runs;
}

function chipElement(view: EditorView, run: DevLinkRun): HTMLElement {
  const a = document.createElement('a');
  a.className = `dev-chip dev-chip-${run.chip.kind}`;
  a.href = run.href;
  a.contentEditable = 'false';
  a.title = run.href;
  a.setAttribute('aria-label', `${run.chip.label}, link`);
  const glyph = document.createElement('b');
  glyph.setAttribute('aria-hidden', 'true');
  glyph.textContent = GLYPH[run.chip.kind];
  const text = document.createElement('span');
  text.textContent = run.chip.text;
  a.append(glyph, text);
  // In the editor a click places the caret after the link and Cmd/Ctrl-click opens it; read-only views open it.
  a.addEventListener('click', e => {
    e.preventDefault();
    if (!view.editable || e.metaKey || e.ctrlKey) { window.open(run.href, '_blank', 'noopener,noreferrer'); return; }
    view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(run.to))).scrollIntoView());
    view.focus();
  });
  return a;
}

const key = new PluginKey<DevLinkRun[]>('devLinkChips');

export const DevLinkChips = Extension.create({
  name: 'devLinkChips',
  addProseMirrorPlugins() {
    return [new Plugin<DevLinkRun[]>({
      key,
      state: {
        init: (_config, state) => devLinkRuns(state.doc),
        apply: (tr, runs) => (tr.docChanged ? devLinkRuns(tr.doc) : runs),
      },
      props: {
        decorations(state) {
          const runs = key.getState(state) ?? [];
          if (!runs.length) return null;
          const { from, to } = state.selection;
          const decorations: Decoration[] = [];
          for (const run of runs) {
            // With the caret inside the link, or a selection over it, the full address shows so it can be edited.
            if (from === to ? from > run.from && from < run.to : from < run.to && to > run.from) continue;
            decorations.push(
              Decoration.widget(run.from, view => chipElement(view, run), { side: -1, key: `${run.from}:${run.to}:${run.href}`, stopEvent: () => true }),
              Decoration.inline(run.from, run.to, { class: 'dev-link-src' }),
            );
          }
          return DecorationSet.create(state.doc, decorations);
        },
      },
    })];
  },
});
