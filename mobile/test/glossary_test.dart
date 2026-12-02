import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

// TAQ-54: terminology rules of docs/glossary.md over every tablet UI string.
// New violations fail. Today's violations are in [allowed] until TAQ-55 fixes
// the copy; each entry is "<file>::<key>::<rule>" and the list may only shrink.

class Rule {
  const Rule(this.name, this.lang, this.pattern);
  final String name;
  final String lang; // id | en | both
  final String pattern;
}

final rules = <Rule>[
  const Rule('galat', 'id', r'\bgalat\b'),
  const Rule('sinkron', 'id', r'sinkron'),
  const Rule('mnt', 'id', r'\bmnt\b'),
  const Rule('petugas', 'id', r'\bpetugas\b'),
  const Rule('silakan', 'id', r'\bsilakan\b'),
  const Rule('e-mail', 'both', r'\be-mail\b'),
  const Rule('EMAIL', 'both', r'\bEMAIL\b'),
  const Rule('NIK/ID', 'both', r'NIK/ID'),
  const Rule('exclamation', 'both', r'!'),
];

// A dictionary starts at a line like `const patrolStringsId = <String, String>{`
// or `static const en = <String, String>{`; its language is the name's suffix.
final header = RegExp(r'const\s+(\w+)\s*=\s*<String,\s*String>\s*\{');
final entry = RegExp(r"'([\w.\-]+)':\s*'((?:[^'\\]|\\.)*)'", dotAll: true);

List<String> violations() {
  final out = <String>[];
  final dir = Directory('lib/l10n');
  final files = dir.listSync().whereType<File>().where((f) => f.path.endsWith('.dart')).toList()
    ..sort((a, b) => a.path.compareTo(b.path));
  for (final f in files) {
    final text = f.readAsStringSync();
    final name = f.uri.pathSegments.last;
    final heads = header.allMatches(text).toList();
    for (final m in entry.allMatches(text)) {
      final h = heads.where((x) => x.start < m.start).toList();
      if (h.isEmpty) continue;
      final map = h.last.group(1)!;
      final lang = RegExp(r'(?:Id|^id)$').hasMatch(map) ? 'id' : (RegExp(r'(?:En|^en)$').hasMatch(map) ? 'en' : '');
      if (lang.isEmpty) continue;
      for (final r in rules) {
        if ((r.lang == 'both' || r.lang == lang) && RegExp(r.pattern, caseSensitive: r.name == 'EMAIL').hasMatch(m.group(2)!)) {
          out.add('$name::${m.group(1)}::${r.name}');
        }
      }
    }
  }
  out.sort();
  return out;
}

// TODO(TAQ-55): remove entries as the copy is fixed.
const allowed = <String>[
  'strings.dart::common.minutes::mnt',
  'strings.dart::dev.signOutConfirm::petugas',
  'strings.dart::lock.empty::petugas',
  'strings.dart::pat.completed::exclamation',
  'strings.dart::pat.dueIn::mnt',
  'strings.dart::pat.overdue::mnt',
  'strings.dart::pat.roundTime::mnt',
  'strings.dart::pending.revokedBody::petugas',
  'strings.dart::sync.lastSync::sinkron',
  'strings.dart::sync.never::sinkron',
  'strings_patrol.dart::pat2.hm::mnt',
  'strings_push.dart::push.channelSystem::sinkron',
  'strings_reports.dart::rep2.dur.hm::mnt',
  'strings_security.dart::err.guard_not_allowed::petugas',
  'strings_security.dart::err.guard_required::petugas',
  'strings_security.dart::err.guard_unknown::petugas',
  'strings_security.dart::err.not_your_record::petugas',
  'strings_security.dart::sec.rosterStale::petugas',
];

void main() {
  test('scans the dictionaries', () {
    final all = Directory('lib/l10n').listSync().whereType<File>().map((f) => f.readAsStringSync()).join();
    expect(entry.allMatches(all).length, greaterThan(300));
    expect(header.allMatches(all).length, greaterThanOrEqualTo(10));
  });

  test('no banned word outside the allowlist', () {
    expect(violations().where((v) => !allowed.contains(v)).toList(), isEmpty);
  });

  test('the allowlist holds no entry that is already fixed', () {
    final now = violations().toSet();
    expect(allowed.where((a) => !now.contains(a)).toList(), isEmpty);
  });
}
