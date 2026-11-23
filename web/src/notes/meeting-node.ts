import { Node, mergeAttributes } from '@tiptap/core';

// The meeting block holds one meeting's controls and status inside a note. Only the
// meeting's ID is stored in the note; everything else lives on the meeting record.
// The React view is attached in Notes (see MeetingBlockView).
export const MeetingBlockNode = Node.create({
  name: 'meetingBlock',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: false,
  addAttributes() {
    return {
      meetingId: {
        default: null,
        parseHTML: element => element.getAttribute('data-meeting-id') || null,
        renderHTML: attributes => (attributes.meetingId ? { 'data-meeting-id': attributes.meetingId } : {}),
      },
    };
  },
  parseHTML() { return [{ tag: 'div[data-meeting-block]' }]; },
  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-meeting-block': '' }), 'Meeting'];
  },
});
