import type { JSONContent } from '@tiptap/core';

type Codec = {
  read(bytes: Uint8Array, name: string): { doc?: string; reason?: string };
  write(bytes: Uint8Array, baseline: string, draft: string): { bytes?: Uint8Array; error?: string };
};
type Runtime = {
  Go: new () => { importObject: WebAssembly.Imports; run(instance: WebAssembly.Instance): Promise<void> };
  mindmaxMarkdownCodec?: Codec;
};

let loading: Promise<Codec> | undefined;

export function markdownCodec(): Promise<Codec> {
  if (!loading) loading = (async () => {
    const runtime = globalThis as unknown as Runtime;
    await new Promise<void>((resolve, reject) => {
      const script = document.createElement('script');
      script.src = '/assets/markdown-wasm.js';
      script.onload = () => resolve();
      script.onerror = () => reject(new Error('Could not load the Markdown converter.'));
      document.head.append(script);
    });
    const go = new runtime.Go();
    const response = await fetch('/assets/markdown-codec.wasm');
    if (!response.ok) throw new Error('Could not load the Markdown converter.');
    const { instance } = await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    void go.run(instance);
    if (!runtime.mindmaxMarkdownCodec) throw new Error('Could not start the Markdown converter.');
    return runtime.mindmaxMarkdownCodec;
  })().catch(error => { loading = undefined; throw error; });
  return loading;
}

export async function parseMarkdownFile(bytes: Uint8Array, name: string): Promise<{ doc?: JSONContent; reason?: string }> {
  const result = (await markdownCodec()).read(bytes, name);
  return result.doc ? { doc: JSON.parse(result.doc) as JSONContent } : { reason: result.reason };
}

export async function rewriteMarkdownFile(bytes: Uint8Array, baseline: string, draft: string): Promise<Uint8Array> {
  const result = (await markdownCodec()).write(bytes, baseline, draft);
  if (!result.bytes) throw new Error(result.error || 'Could not save as Markdown.');
  return result.bytes;
}
