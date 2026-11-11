import { createRequire } from 'node:module';
import { evaluateScenarios, measureUpdates } from './comparison.mjs';
const require = createRequire(import.meta.url);
console.log(JSON.stringify({
  scope: 'Synthetic sync-engine experiment, not a rich-text integration or application capacity benchmark',
  runtime: process.version,
  platform: process.platform,
  architecture: process.arch,
  yjsVersion: require('yjs/package.json').version,
  scenarios: evaluateScenarios(),
  payloadMeasurement: measureUpdates(),
  caveats: [
    'Client IDs are random: the chosen scalar value and replacement ordering may vary.',
    'Payload bytes exclude transport framing, acknowledgements, state-vector handshakes and database history.',
    'The timed loop combines CRDT editing and JSON snapshot serialization; it is not a speed comparison.',
    'Y.Text and nested Y.Map are tested; ProseMirror/Yjs binding, native input methods and mobile memory are not.',
    'Deleted or overwritten visible content needs an application recovery policy even when replicas converge.',
  ],
}, null, 2));
