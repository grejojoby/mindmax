#!/usr/bin/env python3
"""Offline manifest checks, not a speech scorer or an upload authorization service."""
import argparse
from datetime import date
import hashlib
import json
import math
from pathlib import Path, PurePosixPath
import re
import sys
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

SCHEMA = json.loads(Path(__file__).with_name('manifest.schema.v1.json').read_text())
LANGUAGES = ('English', 'Hindi', 'Hinglish')
REQUIRED_CONDITIONS = {'indian_english', 'room_echo', 'quiet_speakers', 'interruptions',
                       'similar_voices', 'technical_vocabulary', 'names', 'amounts',
                       'dates', 'overlap', 'code_switching'}


def schema_errors(value, schema, path='$'):
    """Evaluate exactly the JSON Schema keywords used by the bundled v1 contract."""
    if '$ref' in schema:
        schema = SCHEMA['$defs'][schema['$ref'].removeprefix('#/$defs/')]
    errors = []
    types = schema.get('type', [])
    types = [types] if isinstance(types, str) else types
    predicates = {'object': lambda x: isinstance(x, dict), 'array': lambda x: isinstance(x, list),
                  'string': lambda x: isinstance(x, str), 'null': lambda x: x is None,
                  'boolean': lambda x: isinstance(x, bool),
                  'number': lambda x: type(x) is int or (type(x) is float and math.isfinite(x)),
                  'integer': lambda x: type(x) is int}
    if types and not any(predicates[kind](value) for kind in types):
        return [f'{path}: expected {types}']
    if 'enum' in schema and value not in schema['enum']:
        return [f'{path}: unsupported value']
    if isinstance(value, dict):
        for key in schema.get('required', []):
            if key not in value:
                errors.append(f'{path}.{key}: required')
        for key, child in value.items():
            if key in schema.get('properties', {}):
                errors.extend(schema_errors(child, schema['properties'][key], f'{path}.{key}'))
            elif schema.get('additionalProperties') is False:
                errors.append(f'{path}.{key}: unknown field')
    if isinstance(value, list):
        if len(value) < schema.get('minItems', 0) or len(value) > schema.get('maxItems', math.inf):
            errors.append(f'{path}: invalid item count')
        if schema.get('uniqueItems') and len({json.dumps(item, sort_keys=True) for item in value}) != len(value):
            errors.append(f'{path}: duplicate items')
        for index, child in enumerate(value):
            errors.extend(schema_errors(child, schema['items'], f'{path}[{index}]'))
    if isinstance(value, str):
        if len(value.strip()) < schema.get('minLength', 0):
            errors.append(f'{path}: empty string')
        if 'pattern' in schema and not re.search(schema['pattern'], value):
            errors.append(f'{path}: invalid format')
    if type(value) in (int, float):
        if value < schema.get('minimum', -math.inf) or value > schema.get('maximum', math.inf) or value <= schema.get('exclusiveMinimum', -math.inf):
            errors.append(f'{path}: out of range')
    return errors


def validate(manifest, asset_root=None, scope='local'):
    if scope not in ('local', 'external-audio', 'external-text'):
        raise ValueError('unsupported processing scope')
    errors = schema_errors(manifest, SCHEMA)
    schema_valid = not errors
    report = {'schema_version': '1.0', 'schema_valid': schema_valid, 'manifest_valid': False,
              'errors': errors, 'asset_verification': 'not_requested' if asset_root is None else 'requested',
              'pilot_coverage': {'status': 'incomplete', 'real_audio_hours': 0},
              'release_qualification': {'status': 'not_evaluated', 'reason':
                  'Corpus metadata cannot qualify model quality, bilingual factual support, cost, or resources.'}}
    if not schema_valid:
        return report
    seen_meetings, split_keys, seen_hashes = set(), {}, set()
    real = []
    for meeting in manifest['meetings']:
        mid = meeting['id']

        def fail(message):
            errors.append(f'{mid}: {message}')

        if mid in seen_meetings:
            fail('duplicate meeting ID')
        seen_meetings.add(mid)
        source, permission = meeting['source'], meeting['permissions']
        source_authorized = True
        if source['kind'] == 'real_audio':
            real.append(meeting)
            if permission['participant_consent'] != 'granted':
                fail('real audio needs granted participant consent')
                source_authorized = False
        elif permission['participant_consent'] != 'not_applicable_synthetic':
            fail('synthetic text must be explicitly marked synthetic consent')
            source_authorized = False
        if 'evaluation' not in permission['allowed_uses'] or not permission['local_processing']:
            fail('evaluation allowed use and local processing permission required')
            source_authorized = False
        if scope != 'local' and not permission[scope.replace('-', '_')]:
            fail(f'{scope.replace("-", "_")} permission required for requested scope')
            source_authorized = False
        # A true external flag records permission; this checker never exercises it.
        path = PurePosixPath(source['path'])
        if path.is_absolute() or '..' in path.parts or '\\' in source['path'] or ':' in source['path'] or source['path'] in ('', '.'):
            fail('source path must be relative, local, and stay within the asset root')
        elif asset_root is not None and source_authorized:
            root = Path(asset_root).resolve()
            target = (root / source['path']).resolve()
            if not target.is_relative_to(root):
                fail('source path escapes asset root')
            else:
                try:
                    digest = hashlib.sha256()
                    with target.open('rb') as stream:
                        for chunk in iter(lambda: stream.read(1024 * 1024), b''):
                            digest.update(chunk)
                    if digest.hexdigest() != source['sha256']:
                        fail('source hash mismatch')
                except OSError:
                    fail('source file unavailable')
        if source['sha256'] in seen_hashes:
            fail('duplicate source sha256 (duplicate recordings cannot inflate coverage)')
        seen_hashes.add(source['sha256'])
        speakers = {speaker['id'] for speaker in meeting['speakers']}
        participants = [speaker['participant_id'] for speaker in meeting['speakers']]
        if len(speakers) != len(meeting['speakers']) or len(set(participants)) != len(participants):
            fail('duplicate speaker or participant IDs')
        group = 'heldout' if meeting['split'] == 'heldout' else 'development'
        for kind, key in [('participant', participant) for participant in participants] + [('discussion', meeting['discussion_id'])]:
            previous = split_keys.setdefault((kind, key), group)
            if previous != group:
                fail(f'{kind} leakage between train/dev and heldout')
        if meeting['meeting_date'] is not None:
            try:
                if date.fromisoformat(meeting['meeting_date']).isoformat() != meeting['meeting_date']:
                    fail('meeting_date must be YYYY-MM-DD')
            except ValueError:
                fail('invalid meeting_date')
        if meeting['timezone'] is not None:
            try:
                ZoneInfo(meeting['timezone'])
            except (ZoneInfoNotFoundError, ValueError):
                fail('invalid timezone; use an IANA timezone available on this machine')
        annotation = meeting['annotation']
        if annotation['review_status'] == 'bilingual_adjudicated' and not annotation['review_record_ref']:
            fail('adjudicated annotations require an opaque review record reference')
        turns = {turn['id']: turn for turn in annotation['turns']}
        all_ids = [item['id'] for kind in ('turns', 'actions', 'conclusions') for item in annotation[kind]]
        if len(set(all_ids)) != len(all_ids):
            fail('duplicate annotation ID')

        def citations(values, label, required=False):
            if required and not values:
                fail(f'{label}: missing evidence_ids')
            for value in values:
                if value not in turns:
                    fail(f'{label}: evidence must resolve to a turn in this meeting/revision')

        def span(item, label):
            if not 0 <= item['start_seconds'] < item['end_seconds'] <= meeting['duration_seconds']:
                fail(f'{label}: malformed span')

        for turn in annotation['turns']:
            span(turn, 'turn')
            if turn['revision'] != annotation['revision']:
                fail('turn revision differs from the annotation evidence revision')
            if turn['speaker_id'] not in speakers:
                fail('turn has unknown speaker')
        for overlap in annotation['overlap_spans']:
            span(overlap, 'overlap')
            overlapping_speakers = {turn['speaker_id'] for turn in turns.values()
                if turn['overlap'] and turn['start_seconds'] <= overlap['start_seconds']
                and turn['end_seconds'] >= overlap['end_seconds']}
            if len(overlapping_speakers) < 2:
                fail('overlap span needs overlapping turns from at least two speakers')
        if bool(annotation['overlap_spans']) != ('overlap' in meeting['conditions']):
            fail('overlap condition and annotated spans must agree')
        for switch in annotation['code_switch_spans']:
            span(switch, 'code switch')
            if switch['speaker_id'] not in speakers or not any(
                turn['speaker_id'] == switch['speaker_id'] and set(switch['languages']) <= set(turn['languages'])
                and turn['start_seconds'] <= switch['start_seconds'] < switch['end_seconds'] <= turn['end_seconds']
                for turn in turns.values()):
                fail('code switch span must be inside a mixed-language turn of the same speaker')
        if bool(annotation['code_switch_spans']) != ('code_switching' in meeting['conditions']):
            fail('code_switching condition and annotated spans must agree')
        for action in annotation['actions']:
            citations(action['evidence_ids'], 'action', True)
            owner = action['owner_speaker_id']
            if owner is not None and owner not in speakers:
                fail('action owner must resolve to a meeting-local speaker')
            citations(action['owner_evidence_ids'], 'owner', owner is not None)
            deadline = action['deadline']
            has_deadline = deadline['original_phrase'] is not None or deadline['normalized_date'] is not None
            citations(deadline['evidence_ids'], 'deadline', has_deadline)
            if deadline['normalized_date'] is not None:
                if not meeting['meeting_date'] or not meeting['timezone']:
                    fail('normalized deadline requires meeting date and timezone')
                if not deadline['original_phrase']:
                    fail('normalized deadline requires the original spoken phrase')
                try:
                    if date.fromisoformat(deadline['normalized_date']).isoformat() != deadline['normalized_date']:
                        fail('normalized deadline must be YYYY-MM-DD')
                except ValueError:
                    fail('invalid normalized deadline date')
        conclusions = {item['id']: item for item in annotation['conclusions']}
        for conclusion in conclusions.values():
            citations(conclusion['evidence_ids'], 'conclusion', True)
            if conclusion['kind'] == 'conditional' and not conclusion['conditions']:
                fail('conditional conclusion needs conditions')
            for superseded in conclusion['supersedes_ids']:
                if superseded not in conclusions or superseded == conclusion['id']:
                    fail('supersedes must resolve to another conclusion in this meeting')
                    continue
                prior = conclusions[superseded]
                if all(key in turns for key in conclusion['evidence_ids'] + prior['evidence_ids']):
                    if max(turns[key]['start_seconds'] for key in conclusion['evidence_ids']) <= max(turns[key]['start_seconds'] for key in prior['evidence_ids']):
                        fail('supersedes must cite a later turn than the prior conclusion')
    report['manifest_valid'] = not errors
    hours = {language: round(sum(m['duration_seconds'] for m in real if m['language'] == language) / 3600, 4) for language in LANGUAGES}
    counts = {label: sum(1 for m in real if count(len(m['speakers']))) for label, count in
              [('2', lambda n: n == 2), ('4', lambda n: n == 4), ('6-8', lambda n: 6 <= n <= 8)]}
    conditions = set().union(*(set(m['conditions']) for m in real))
    long_languages = {m['language'] for m in real if 3600 <= m['duration_seconds'] <= 7200}
    gaps = []
    for language in LANGUAGES:
        if sum(m['duration_seconds'] for m in real if m['language'] == language) < 14400:
            gaps.append(f'{language}: needs at least 4 real hours')
        if language not in long_languages:
            gaps.append(f'{language}: needs a real 60-120 minute meeting')
        if not any(m['language'] == language and m['split'] == 'heldout' for m in real):
            gaps.append(f'{language}: needs a heldout meeting')
    gaps.extend(f'needs speaker count {label}' for label, count in counts.items() if count == 0)
    gaps.extend(f'needs condition {condition}' for condition in sorted(REQUIRED_CONDITIONS - conditions))
    if errors:
        gaps.append('manifest validation must pass before any coverage can be accepted')
    report['pilot_coverage'] = {'status': 'complete' if not gaps else 'incomplete',
        'real_audio_hours': round(sum(m['duration_seconds'] for m in real) / 3600, 4),
        'hours_by_language': hours, 'speaker_count_meetings': counts,
        'synthetic_meetings_excluded': len(manifest['meetings']) - len(real), 'gaps': gaps,
        'bilingual_ground_truth_ready': bool(real) and not errors and all(m['annotation']['review_status'] == 'bilingual_adjudicated' for m in real)}
    return report


def load_manifest(path):
    def no_duplicates(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError('duplicate JSON object key')
            result[key] = value
        return result
    return json.loads(Path(path).read_text(encoding='utf-8'), object_pairs_hook=no_duplicates,
                      parse_constant=lambda _: (_ for _ in ()).throw(ValueError('non-finite JSON number')))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('manifest', type=Path)
    parser.add_argument('--asset-root', type=Path, help='opt in to local file existence and SHA-256 checks; never uploads')
    parser.add_argument('--scope', choices=('local', 'external-audio', 'external-text'), default='local', help='check explicit permissions for a proposed processing scope; never sends data')
    parser.add_argument('--require-pilot', action='store_true', help='also fail unless real corpus coverage and bilingual review are complete')
    args = parser.parse_args()
    try:
        result = validate(load_manifest(args.manifest), args.asset_root, args.scope)
    except (OSError, ValueError, RecursionError):
        result = {'schema_valid': False, 'manifest_valid': False, 'errors': ['Manifest is unreadable or invalid JSON.']}
    passed = result['manifest_valid']
    if args.require_pilot and passed:
        if args.asset_root is None:
            result['pilot_coverage']['gaps'].append('asset verification')
            result['pilot_coverage']['status'] = 'incomplete'
        coverage = result['pilot_coverage']
        passed = coverage['status'] == 'complete' and coverage['bilingual_ground_truth_ready']
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 0 if passed else 1


if __name__ == '__main__':
    sys.exit(main())
