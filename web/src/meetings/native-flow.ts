import type { Meeting, MeetingsApi } from './api.ts';
import { NativeBridge, type NativeEngine } from './native-bridge.ts';

const LANGUAGE_NAMES = { en: 'English', hi: 'Hindi', hinglish: 'Hinglish' } as const;

/** Registers the meeting on the server, then asks the Mac app to start recording. */
export async function startNativeMeeting(bridge: NativeBridge, api: Pick<MeetingsApi, 'create'>, args: { id: string; title: string; noteId: string }): Promise<void> {
  await api.create(args.id, args.title, 'native', args.noteId);
  await bridge.start(args.id, args.title);
}

/**
 * The Mac processes the recording (on device or with FastRouter, with its own consent
 * prompt) and returns a transcript and minutes. The page delivers them to the server,
 * which validates them again. Nothing is delivered if the Mac reports an error.
 */
export async function processNativeMeeting(bridge: NativeBridge, api: Pick<MeetingsApi, 'results'>, args: {
  meetingId: string; engine: NativeEngine; spokenLocale: string; outputLanguage: keyof typeof LANGUAGE_NAMES;
}): Promise<Meeting> {
  const result = await bridge.process({ meetingId: args.meetingId, engine: args.engine, spokenLocale: args.spokenLocale, outputLanguage: LANGUAGE_NAMES[args.outputLanguage] });
  return api.results(args.meetingId, { transcript: result.transcript, minutes: result.minutes });
}
