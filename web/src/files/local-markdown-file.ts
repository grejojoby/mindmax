const limit = 4 * 1024 * 1024;

export type FileSnapshot = { name: string; bytes: Uint8Array; size: number; modified: number };
export type LocalMarkdownFile = {
  read(): Promise<FileSnapshot | null>;
  write(expected: FileSnapshot, bytes: Uint8Array): Promise<boolean>;
  copy(name: string, bytes: Uint8Array): Promise<void>;
  dirty?(dirty: boolean): void;
};

type PickerHandle = {
  getFile(): Promise<File>;
  isSameEntry(handle: PickerHandle): Promise<boolean>;
  createWritable(options?: { mode: 'exclusive' }): Promise<{
    write(bytes: Uint8Array): Promise<void>; close(): Promise<void>; abort(): Promise<void>;
  }>;
};
type Pickers = {
  showOpenFilePicker?(options: typeof pickerOptions): Promise<PickerHandle[]>;
  showSaveFilePicker?(options: typeof pickerOptions & { suggestedName: string }): Promise<PickerHandle>;
};
const pickers = globalThis as unknown as Pickers;
const pickerOptions = { types: [{ description: 'Markdown', accept: { 'text/markdown': ['.md', '.markdown'] } }] };
type Bridge = { postMessage(input: object): Promise<unknown> };
const bridge = typeof location !== 'undefined' && location.protocol === 'mindmax-document:'
  ? (window as unknown as { webkit?: { messageHandlers?: { markdownDocument?: Bridge } } }).webkit?.messageHandlers?.markdownDocument
  : undefined;

export function sameFile(a: FileSnapshot | null, b: FileSnapshot | null): boolean {
  if (!a || !b) return a === b;
  if (a.size > limit && a.modified !== b.modified) return false;
  return a.size === b.size && a.bytes.length === b.bytes.length && a.bytes.every((byte, i) => byte === b.bytes[i]);
}

function encode(bytes: Uint8Array): string {
  let value = '';
  for (let i = 0; i < bytes.length; i += 8192) value += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return btoa(value);
}
function decode(value: string): Uint8Array {
  return Uint8Array.from(atob(value), ch => ch.charCodeAt(0));
}

export function nativeMarkdownFile(): LocalMarkdownFile | null {
  if (!bridge) return null;
  const call = (op: string, payload?: object) => bridge.postMessage({ op, ...payload });
  return {
    async read() {
      const raw = await call('read') as (Omit<FileSnapshot, 'bytes'> & { bytes: string }) | null;
      return raw ? { ...raw, bytes: decode(raw.bytes) } : null;
    },
    async write(expected, bytes) {
      return await call('write', { expected: encode(expected.bytes), bytes: encode(bytes) }) === true;
    },
    async copy(name, bytes) { await call('copy', { name, bytes: encode(bytes) }); },
    dirty(dirty) { void call('dirty', { dirty }).catch(() => {}); },
  };
}

export const canOpenMarkdown = () => !!pickers.showOpenFilePicker;

export async function pickMarkdownFile(): Promise<LocalMarkdownFile> {
  if (!pickers.showOpenFilePicker) throw new Error('This browser cannot open local files for editing.');
  const [handle] = await pickers.showOpenFilePicker(pickerOptions);
  async function read(): Promise<FileSnapshot | null> {
    try {
      const file = await handle.getFile();
      return { name: file.name, size: file.size, modified: file.lastModified, bytes: new Uint8Array(await file.slice(0, limit + 1).arrayBuffer()) };
    } catch (reason) {
      if (reason instanceof DOMException && reason.name === 'NotFoundError') return null;
      throw reason;
    }
  }
  return {
    read,
    async write(expected, bytes) {
      if (!sameFile(expected, await read())) return false;
      if (sameFile(expected, { ...expected, size: bytes.length, bytes })) return true;
      const stream = await handle.createWritable({ mode: 'exclusive' });
      try {
        await stream.write(bytes);
        // In Chromium the write reaches the selected file only at close().
        if (!sameFile(expected, await read())) { await stream.abort(); return false; }
        await stream.close();
        return true;
      } catch (error) { await stream.abort().catch(() => {}); throw error; }
    },
    async copy(name, bytes) {
      if (!pickers.showSaveFilePicker) throw new Error('This browser cannot save a draft copy.');
      const dest = await pickers.showSaveFilePicker({ ...pickerOptions, suggestedName: name });
      if (await handle.isSameEntry(dest)) throw new Error('Choose a different filename for the draft.');
      const stream = await dest.createWritable({ mode: 'exclusive' });
      try { await stream.write(bytes); await stream.close(); }
      catch (error) { await stream.abort().catch(() => {}); throw error; }
    },
  };
}
