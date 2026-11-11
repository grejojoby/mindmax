"""Synthetic contract tests; none of these objects represent recordings."""
import copy
import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('meeting_validate', HERE / 'validate.py')
validator = importlib.util.module_from_spec(spec)
spec.loader.exec_module(validator)


class ManifestTests(unittest.TestCase):
    def setUp(self):
        self.manifest = json.loads((HERE / 'example.synthetic.json').read_text())
        self.meeting = self.manifest['meetings'][0]

    def errors(self):
        return '\n'.join(validator.validate(self.manifest)['errors'])

    def test_synthetic_is_valid_but_never_corpus_or_release_evidence(self):
        result = validator.validate(self.manifest)
        self.assertEqual(result['errors'], [])
        self.assertEqual(result['pilot_coverage']['real_audio_hours'], 0)
        self.assertEqual(result['pilot_coverage']['status'], 'incomplete')
        self.assertEqual(result['release_qualification']['status'], 'not_evaluated')

    def test_missing_external_permission_fails_closed(self):
        del self.meeting['permissions']['external_audio']
        self.assertIn('external_audio', self.errors())

    def test_external_audio_and_text_permissions_are_independent(self):
        self.meeting['permissions']['external_audio'] = True
        self.assertEqual(validator.validate(self.manifest, scope='external-audio')['errors'], [])
        self.assertIn('external_text', '\n'.join(validator.validate(self.manifest, scope='external-text')['errors']))

    def test_denied_permissions_never_open_sample_bytes(self):
        for denial in ('consent', 'allowed_use', 'local', 'external-audio', 'external-text'):
            with self.subTest(denial=denial), tempfile.TemporaryDirectory() as tmp:
                manifest = copy.deepcopy(self.manifest)
                meeting = manifest['meetings'][0]
                permission = meeting['permissions']
                scope = 'local'
                if denial == 'consent':
                    meeting['source']['kind'] = 'real_audio'
                elif denial == 'allowed_use':
                    permission['allowed_uses'] = []
                elif denial == 'local':
                    permission['local_processing'] = False
                else:
                    scope = denial
                # No source exists: opening it at all would breach the permission gate.
                with patch.object(Path, 'open', side_effect=PermissionError('sample must stay unread')) as open_file:
                    report = validator.validate(manifest, Path(tmp), scope)
                self.assertFalse(report['manifest_valid'])
                self.assertTrue(report['errors'])
                open_file.assert_not_called()

    def test_real_audio_requires_consent_and_evaluation_use(self):
        self.meeting['source']['kind'] = 'real_audio'
        self.assertIn('consent', self.errors())
        self.meeting['permissions']['participant_consent'] = 'granted'
        self.meeting['permissions']['allowed_uses'] = []
        self.assertIn('evaluation', self.errors())

    def test_heldout_speakers_discussions_and_hashes_are_disjoint(self):
        other = copy.deepcopy(self.meeting)
        other.update(id='meeting-002', split='heldout')
        self.manifest['meetings'].append(other)
        for term in ('participant', 'discussion', 'sha256'):
            self.assertIn(term, self.errors())

    def test_bad_spans_and_duplicate_ids(self):
        self.meeting['annotation']['turns'][0]['end_seconds'] = 1000
        self.meeting['annotation']['turns'].append(copy.deepcopy(self.meeting['annotation']['turns'][1]))
        self.assertIn('span', self.errors())
        self.assertIn('duplicate', self.errors())

    def test_missing_and_cross_meeting_citations(self):
        action = self.meeting['annotation']['actions'][0]
        action['evidence_ids'] = []
        self.assertIn('evidence_ids', self.errors())
        action['evidence_ids'] = ['meeting-999:turn-1']
        self.assertIn('evidence', self.errors())

    def test_date_needs_meeting_date_timezone_and_citation(self):
        action = self.meeting['annotation']['actions'][0]
        action['deadline']['normalized_date'] = '2026-11-16'
        self.assertIn('date and timezone', self.errors())
        self.meeting['meeting_date'] = '2026-11-11'
        self.meeting['timezone'] = 'Asia/Kolkata'
        self.assertEqual(self.errors(), '')
        action['deadline']['evidence_ids'] = []
        self.assertIn('deadline', self.errors())

    def test_owner_and_reversal_must_resolve(self):
        self.meeting['annotation']['actions'][0]['owner_speaker_id'] = 'speaker-999'
        self.meeting['annotation']['conclusions'][0]['supersedes_ids'] = ['decision-999']
        self.assertIn('owner', self.errors())
        self.assertIn('supersedes', self.errors())

    def test_unknown_fields_and_invalid_dates_rejected(self):
        self.meeting['email'] = 'not-allowed'
        self.meeting['meeting_date'] = '2026-02-30'
        self.assertIn('email', self.errors())
        del self.meeting['email']
        self.assertIn('meeting_date', self.errors())

    def test_file_verification_checks_hash_and_confines_paths(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'fixture.txt').write_text('changed')
            self.meeting['source']['path'] = 'fixture.txt'
            self.assertIn('hash mismatch', '\n'.join(validator.validate(self.manifest, root)['errors']))
            self.meeting['source']['path'] = '../outside.wav'
            self.assertIn('path', self.errors())

    def test_cli_default_reports_no_file_verification(self):
        result = subprocess.run([sys.executable, str(HERE / 'validate.py'), str(HERE / 'example.synthetic.json')], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout)['asset_verification'], 'not_requested')

    def test_wrong_annotation_revision_is_rejected(self):
        self.meeting['annotation']['turns'][0]['revision'] = 2
        self.assertIn('revision', self.errors())

    def test_pilot_gate_cannot_pass_without_local_hash_verification(self):
        result = subprocess.run([sys.executable, str(HERE / 'validate.py'), str(HERE / 'example.synthetic.json'), '--require-pilot'], capture_output=True, text=True)
        self.assertEqual(result.returncode, 1)
        self.assertIn('asset verification', json.loads(result.stdout)['pilot_coverage']['gaps'])

    def test_complete_metadata_coverage_still_does_not_qualify_a_model(self):
        # Generated metadata exercises arithmetic, not a real corpus claim.
        meetings = []
        for language_index, language in enumerate(('English', 'Hindi', 'Hinglish')):
            for index in range(4):
                meeting = copy.deepcopy(self.meeting)
                unique = language_index * 4 + index + 1
                meeting.update(id=f'meeting-{unique}', discussion_id=f'discussion-{unique}', language=language,
                               split='heldout' if index == 3 else 'dev', duration_seconds=3600)
                meeting['source'].update(kind='real_audio', sha256=f'{unique:064x}')
                meeting['permissions']['participant_consent'] = 'granted'
                meeting['annotation'].update(review_status='bilingual_adjudicated', review_record_ref='private-review-record')
                count = (2, 4, 6, 8)[index]
                meeting['speakers'] = [{'id': f'speaker-{speaker+1}', 'participant_id': f'p-{unique * 10 + speaker:016x}'} for speaker in range(count)]
                meeting['conditions'] += sorted(validator.REQUIRED_CONDITIONS - set(meeting['conditions']) - {'overlap'})
                meeting['conditions'].append('overlap')
                meeting['annotation']['turns'][0].update(end_seconds=6, overlap=True)
                meeting['annotation']['turns'][1]['overlap'] = True
                meeting['annotation']['overlap_spans'] = [{'start_seconds': 5, 'end_seconds': 6}]
                meetings.append(meeting)
        self.manifest['meetings'] = meetings
        report = validator.validate(self.manifest)
        self.assertEqual(report['errors'], [])
        self.assertEqual(report['pilot_coverage']['real_audio_hours'], 12)
        self.assertEqual(report['pilot_coverage']['status'], 'complete')
        self.assertTrue(report['pilot_coverage']['bilingual_ground_truth_ready'])
        self.assertEqual(report['release_qualification']['status'], 'not_evaluated')

    def test_wrong_enum_shape_is_reported_instead_of_crashing(self):
        self.meeting['source']['kind'] = ['real_audio']
        self.assertIn('source.kind', self.errors())

    def test_huge_duration_fails_as_data_instead_of_crashing(self):
        self.meeting['duration_seconds'] = 10 ** 1000
        self.assertIn('duration_seconds', self.errors())

    def test_duplicate_json_keys_are_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / 'duplicate.json'
            path.write_text('{"schema_version": "1.0", "schema_version": "1.0"}')
            with self.assertRaisesRegex(ValueError, 'duplicate'):
                validator.load_manifest(path)

    def test_malformed_json_cli_returns_structured_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / 'bad.json'
            path.write_text('{')
            result = subprocess.run([sys.executable, str(HERE / 'validate.py'), str(path)], capture_output=True, text=True)
            self.assertEqual(result.returncode, 1)
            self.assertFalse(json.loads(result.stdout)['schema_valid'])


if __name__ == '__main__':
    unittest.main()
