import 'package:flutter/material.dart';

import '../core/core.dart';

List<Json> items(dynamic data) => data is Map && data['items'] is List
    ? (data['items'] as List).whereType<Json>().toList()
    : [];

String fileSize(dynamic value) {
  if (value is! num || value < 0) return '未知';
  if (value >= 1 << 30) return '${(value / (1 << 30)).toStringAsFixed(1)} GB';
  if (value >= 1 << 20) return '${(value / (1 << 20)).toStringAsFixed(1)} MB';
  if (value >= 1024) return '${(value / 1024).toStringAsFixed(1)} KB';
  return '$value B';
}

int number(dynamic value) => int.tryParse('$value') ?? 0;
String clock(int ms) {
  final t = Duration(milliseconds: ms);
  String two(int n) => n.toString().padLeft(2, '0');
  return '${t.inHours > 0 ? '${t.inHours}:' : ''}${two(t.inMinutes % 60)}:${two(t.inSeconds % 60)}';
}

class Library extends ChangeNotifier {
  Library(this.bridge, this.user);
  final Core bridge;
  Json user;
  List<Json> sources = [];
  List<Json> _records = [];
  int _revision = 0;
  bool _disposed = false;
  bool? _privacyOverride;
  bool _privacySaving = false;

  static const visualPrivacyKey = 'visualPrivacy';
  bool get visualPrivacy =>
      !bridge.family &&
      (_privacyOverride ??
          (value('preference', visualPrivacyKey)?['value'] != false));
  bool get privacySaving => _privacySaving;

  bool obscures(String sourceId) {
    if (!visualPrivacy || sourceId == 'playlet') return false;
    final source = sources.where((item) => item['id'] == sourceId).firstOrNull;
    return source == null || source['adult'] == true;
  }

  Future<void> toggleVisualPrivacy() async {
    if (_privacySaving || bridge.family) return;
    final next = !visualPrivacy;
    _privacySaving = true;
    if (next) _privacyOverride = true;
    notifyListeners();
    try {
      await preference(visualPrivacyKey, next);
      _privacyOverride = next;
    } catch (_) {
      _privacyOverride = true;
      rethrow;
    } finally {
      _privacySaving = false;
      if (!_disposed) notifyListeners();
    }
  }

  Future<void> load() async {
    sources = items(await bridge.call('sources'));
    await reload();
  }

  Future<void> reload() async {
    final revision = ++_revision;
    final records = items(await bridge.call('library'));
    if (!_disposed && revision == _revision) {
      _records = records;
      notifyListeners();
    }
  }

  Iterable<Json> records(String kind) =>
      _records.where((e) => e['kind'] == kind);
  Json? value(String kind, String key) =>
      records(kind).where((e) => e['key'] == key).firstOrNull?['value'];
  Iterable<Json> get recent sync* {
    final seen = <String>{};
    for (final r in records('progress')) {
      final Json p = r['value'];
      if (seen.add(p['drama']['id'])) yield p;
    }
  }

  Json? resume(Json drama) =>
      recent.where((p) => p['drama']['id'] == drama['id']).firstOrNull;
  static const defaultVolumeKey = 'defaultVolume';
  static const restrictedVolumeKey = 'restrictedDefaultVolume';

  int defaultVolume({bool restricted = false}) {
    final regular = _savedVolume(defaultVolumeKey) ?? 100;
    return restricted ? _savedVolume(restrictedVolumeKey) ?? regular : regular;
  }

  int? _savedVolume(String key) {
    final stored = value('preference', key)?['value'];
    if (stored is num &&
        stored >= 0 &&
        stored <= 100 &&
        stored == stored.round()) {
      return stored.toInt();
    }
    return null;
  }

  bool get light => value('preference', 'theme')?['value'] == 'light';
  Json? source(String id) => sources
      .where((s) => s['id'] == id && s['available'] != false)
      .firstOrNull;
  Json? get selected =>
      source(value('preference', 'source')?['value'] ?? '') ??
      source('hongguo') ??
      sources.where((s) => s['available'] != false).firstOrNull;
  String sourceName(Json drama) =>
      source(drama['source'] ?? '')?['name'] ?? drama['source'] ?? '未知站源';

  Future<void> change(String kind, String key, [Json? value]) async {
    await bridge.call(value == null ? 'forget' : 'save', {
      'kind': kind,
      'key': key,
      'value': ?value,
    });
    await reload();
  }

  Future<void> preference(String key, Object choice) =>
      change('preference', key, {'value': choice});

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }
}
