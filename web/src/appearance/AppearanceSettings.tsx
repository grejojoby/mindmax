import { useEffect, useState } from 'react';
import { readAppearance, saveAppearance, type Appearance } from './appearance.ts';

/** Settings ▸ Appearance (frame 7): theme, note font and text size, on this device. */
export function AppearanceSettings() {
  const [value, setValue] = useState<Appearance>(() => readAppearance());
  useEffect(() => {
    const changed = (e: Event) => setValue((e as CustomEvent<Appearance>).detail);
    window.addEventListener('mindmax-appearance', changed);
    return () => window.removeEventListener('mindmax-appearance', changed);
  }, []);
  const set = (change: Partial<Appearance>) => saveAppearance({ ...value, ...change });
  const choice = <K extends keyof Appearance>(key: K, label: string, options: [Appearance[K], string][]) => <fieldset className="settings-choice">
    <legend>{label}</legend>
    <div className="settings-segments">{options.map(([v, text]) => <label key={v} className={value[key] === v ? 'is-on' : undefined}>
      <input type="radio" name={`appearance-${key}`} checked={value[key] === v} onChange={() => set({ [key]: v } as Partial<Appearance>)} />{text}
    </label>)}</div>
  </fieldset>;
  return <section className="settings-section" aria-labelledby="appearance-title">
    <h2 id="appearance-title" tabIndex={-1}>Appearance</h2>
    {choice('theme', 'Theme', [['system', 'System'], ['light', 'Light'], ['dark', 'Dark']])}
    {choice('font', 'Note font', [['sans', 'Sans'], ['serif', 'Serif'], ['mono', 'Mono']])}
    {choice('size', 'Text size', [['default', 'Default'], ['small', 'Small']])}
    <p className="settings-hint">Remembered on this device. Full width is in each note's ⋯ menu; ⇧⌘L switches light and dark.</p>
  </section>;
}
