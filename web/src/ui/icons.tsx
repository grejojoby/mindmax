// 16px line icons for the sidebar (ui-refresh storyboard, frame 4). Decorative: callers label the control.
const paths: Record<string, string> = {
  home: 'M2.5 7.5 8 3l5.5 4.5V13a.5.5 0 0 1-.5.5H10V10H6v3.5H3a.5.5 0 0 1-.5-.5Z',
  today: 'M3 3.5h10v9.5H3zM3 6.5h10M5.5 2v3M10.5 2v3',
  tasks: 'M3 4.5l1.2 1.2L6.5 3.4M3 10.5l1.2 1.2 2.3-2.3M8.5 4.5H13M8.5 10.5H13',
  decisions: 'M4 2.5v11M4 3.5h8l-1.8 2.7L12 8.9H4',
  shared: 'M6 7.5a2 2 0 1 0 0-4 2 2 0 0 0 0 4ZM2.5 13c.4-2.2 1.8-3.5 3.5-3.5s3.1 1.3 3.5 3.5M10.5 7a1.6 1.6 0 1 0 0-3.2M11.5 9.6c1.1.4 1.8 1.5 2 3.4',
  agent: 'M8 2.5l1.3 3.2 3.2 1.3-3.2 1.3L8 11.5 6.7 8.3 3.5 7l3.2-1.3ZM12.5 11l.6 1.4 1.4.6-1.4.6-.6 1.4-.6-1.4-1.4-.6 1.4-.6Z',
  settings: 'M8 10a2 2 0 1 0 0-4 2 2 0 0 0 0 4ZM8 1.8v1.7M8 12.5v1.7M1.8 8h1.7M12.5 8h1.7M3.6 3.6l1.2 1.2M11.2 11.2l1.2 1.2M3.6 12.4l1.2-1.2M11.2 4.8l1.2-1.2',
  trash: 'M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.6 8.5h5.8l.6-8.5',
  restore: 'M2.8 8a5.2 5.2 0 1 0 1.6-3.8M2.5 2.5v3h3',
  edit: 'M10.5 2.8l2.7 2.7L6 12.7l-3.2.5.5-3.2Z',
  sidebar: 'M2.5 3h11v10h-11zM6 3v10',
  search: 'M7 11.5a4.5 4.5 0 1 0 0-9 4.5 4.5 0 0 0 0 9ZM10.3 10.3 13.5 13.5',
  plus: 'M8 3v10M3 8h10',
  page: 'M4 2.5h5.5L12 5v8.5H4zM9.5 2.5V5H12',
};
export function Icon({ name }: { name: keyof typeof paths | string }) {
  return <svg className="ui-icon" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false"><path d={paths[name] ?? ''} /></svg>;
}
