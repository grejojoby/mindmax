// In-page accessibility check used in browser passes (docs/evaluations/projects-phone-pass.md): paste into the
// browser console or a devtools evaluate call. Returns a list of problems: visible form controls and buttons without
// an accessible name, images without alt, duplicate ids, and dialogs without a name. It is not a full audit
// (no contrast or reading-order checks).
(() => {
  const visible = e => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0 && !e.closest('[hidden]'); };
  const name = e => {
    if (e.getAttribute('aria-label')) return e.getAttribute('aria-label');
    const by = e.getAttribute('aria-labelledby'); if (by) return by.split(' ').map(id => document.getElementById(id)?.textContent ?? '').join(' ').trim();
    if (e.id) { const l = document.querySelector(`label[for="${CSS.escape(e.id)}"]`); if (l) return l.textContent.trim(); }
    const wrap = e.closest('label'); if (wrap) return wrap.textContent.trim();
    if (e.tagName === 'BUTTON') return e.textContent.trim();
    return e.getAttribute('title') || e.getAttribute('placeholder') || '';
  };
  const problems = [];
  for (const e of document.querySelectorAll('input, select, textarea, button')) {
    if (!visible(e) || e.type === 'hidden') continue;
    if (!name(e)) problems.push(`no name: ${e.tagName.toLowerCase()}.${e.className}`);
  }
  for (const img of document.querySelectorAll('img')) if (visible(img) && !img.hasAttribute('alt')) problems.push('img without alt');
  const ids = {}; for (const e of document.querySelectorAll('[id]')) ids[e.id] = (ids[e.id] || 0) + 1;
  for (const [id, n] of Object.entries(ids)) if (n > 1) problems.push(`duplicate id ${id}`);
  for (const e of document.querySelectorAll('[role=dialog]')) if (!e.getAttribute('aria-labelledby') && !e.getAttribute('aria-label')) problems.push('dialog without a name');
  return problems;
})()
