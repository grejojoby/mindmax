import { validID } from './api.ts';

export type Attachment = { id: string; noteId: string; name: string; mediaType: string; size: number; createdAt: string };
export type AttachmentLimits = { maxFileBytes: number; maxNoteFiles: number; maxAccountFiles: number; maxAccountBytes: number };
export type AttachmentList = { attachments: Attachment[]; limits: AttachmentLimits; usage: { bytes: number; files: number } };
export type UploadIntent = Readonly<{ id: string; noteId: string; file: File }>;
export const defaultAttachmentLimits: AttachmentLimits = { maxFileBytes: 25 * 1024 * 1024, maxNoteFiles: 100, maxAccountFiles: 1000, maxAccountBytes: 1024 * 1024 * 1024 };
export const attachmentAccept = '.pdf,.png,.jpg,.jpeg,.gif,.webp,.txt,.md,.csv';
const mediaTypes = new Set(['application/pdf', 'image/png', 'image/jpeg', 'image/gif', 'image/webp', 'text/plain', 'text/plain; charset=utf-8', 'text/markdown', 'text/csv']);
const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value);
const counter = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
const validName = (value: unknown): value is string => typeof value === 'string' && value.length > 0 && Array.from(value).length <= 180 && !/[\p{Cc}\p{Cs}\\/]/u.test(value) && !/^\.+$/.test(value);
export function validAttachment(value: unknown, noteId: string): value is Attachment {
  return object(value) && validID(value.id) && validID(value.noteId) && value.noteId === noteId && validName(value.name) && typeof value.mediaType === 'string' && mediaTypes.has(value.mediaType) && counter(value.size) && value.size > 0 && typeof value.createdAt === 'string' && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z$/.test(value.createdAt) && Number.isFinite(Date.parse(value.createdAt));
}
export function validAttachmentList(value: unknown, noteId: string): value is AttachmentList {
  if (!object(value) || !Array.isArray(value.attachments) || value.attachments.length > 100 || !value.attachments.every(item => validAttachment(item, noteId))) return false;
  const ids = value.attachments.map(item => item.id);
  if (ids.some((id, i) => i > 0 && ids[i - 1] >= id)) return false;
  const limits = value.limits, usage = value.usage;
  return object(limits) && ['maxFileBytes', 'maxNoteFiles', 'maxAccountFiles', 'maxAccountBytes'].every(key => counter(limits[key]) && (limits[key] as number) > 0) && object(usage) && counter(usage.bytes) && counter(usage.files);
}
export function validateFile(file: Pick<File, 'name' | 'size'>, limits: AttachmentLimits): string {
  if (!validName(file.name)) return 'Use a file name of 1–180 characters without slashes or control characters.';
  if (!/\.(?:pdf|png|jpe?g|gif|webp|txt|md|csv)$/i.test(file.name)) return 'This file type is not supported. Choose PDF, an image, or a text file.';
  if (!counter(file.size) || file.size === 0) return 'Empty files cannot be attached.';
  if (file.size > limits.maxFileBytes) return `This file is too large. Choose a file up to ${formatFileSize(limits.maxFileBytes)}.`;
  return '';
}
export function createUploadIntent(noteId: string, file: File, makeID = () => crypto.randomUUID()): UploadIntent {
  const id = makeID();
  if (!validID(noteId) || !validID(id)) throw new Error('Invalid attachment ID');
  return Object.freeze({ id, noteId, file });
}
export function acknowledgeUpload(value: unknown, intent: UploadIntent): Attachment {
  if (!object(value) || !validAttachment(value.attachment, intent.noteId) || value.attachment.id !== intent.id || value.attachment.name !== intent.file.name || value.attachment.size !== intent.file.size) throw new Error('Invalid upload acknowledgement');
  return value.attachment;
}
export const retainUploadIntent = (status: unknown) => ![400, 413, 415, 422].includes(status as number);
export function attachmentDownloadURL(id: string): string {
  if (!validID(id)) throw new Error('Invalid attachment ID');
  return '/api/v1/attachments/' + id;
}
export function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${Number((bytes / 1024).toFixed(1))} KiB`;
  return `${Number((bytes / 1024 / 1024).toFixed(1))} MiB`;
}
export function attachmentErrorMessage(error: unknown): string {
  const status = object(error) ? error.status : undefined;
  if (status === 401) return 'Your session expired. Your selected file is still here. Sign in again in another tab, then retry.';
  if (status === 413) return 'This file exceeds a size or storage limit. Choose a smaller file or try again later.';
  if (status === 415 || status === 422) return 'This file is unsupported or could not be verified. Choose another PDF, image, or UTF-8 text file.';
  if (status === 400) return 'This file could not be accepted. Check its name and choose it again.';
  if (status === 429) return 'The server is busy. Your selected file is still here; retry shortly.';
  if (status === 404) return 'This note is no longer available. Your selected file is still here.';
  if (status === 409) return 'This upload could not be confirmed because its ID conflicts. Discard the pending upload to choose the file again.';
  return 'Could not confirm the upload. Retry sends the same file safely.';
}
async function attachmentRequest(path: string, signal: AbortSignal, init?: RequestInit): Promise<unknown> {
  const controller = new AbortController();
  const abort = () => controller.abort();
  signal.addEventListener('abort', abort, { once: true });
  if (signal.aborted) abort();
  const timer = setTimeout(abort, 120000);
  try {
    const response = await fetch(path, { ...init, credentials: 'same-origin', signal: controller.signal, cache: 'no-store' });
    const chunks: Uint8Array[] = [];
    let bytes = 0;
    const reader = response.body?.getReader();
    if (reader) {
      while (true) {
        const part = await reader.read();
        if (part.done) break;
        bytes += part.value.byteLength;
        if (bytes > 256 * 1024) { await reader.cancel(); throw new Error('Attachment response too large'); }
        chunks.push(part.value);
      }
    }
    const body: unknown = JSON.parse(await new Blob(chunks).text());
    if (!object(body)) throw new Error('Invalid attachment response');
    if (response.status !== 200) throw Object.assign(new Error('Attachment request failed'), { status: response.status });
    return body;
  } finally {
    clearTimeout(timer);
    signal.removeEventListener('abort', abort);
  }
}
export async function listAttachments(noteId: string, signal: AbortSignal): Promise<AttachmentList> {
  if (!validID(noteId)) throw new Error('Invalid note ID');
  const data = await attachmentRequest('/api/v1/attachments?noteId=' + noteId, signal);
  if (!validAttachmentList(data, noteId)) throw new Error('Invalid attachment list');
  return data;
}
export async function uploadAttachment(intent: UploadIntent, signal: AbortSignal): Promise<Attachment> {
  if (!validID(intent.noteId)) throw new Error('Invalid note ID');
  const data = await attachmentRequest(attachmentDownloadURL(intent.id) + '?noteId=' + intent.noteId, signal, { method: 'PUT', headers: { 'Content-Type': 'application/octet-stream', 'X-Filename': encodeURIComponent(intent.file.name) }, body: intent.file });
  return acknowledgeUpload(data, intent);
}
