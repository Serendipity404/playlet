import 'dart:convert';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/material.dart';

import '../core/core.dart';
import '../core/source_session.dart';
import 'about.dart';
import 'admin.dart';
import 'brand.dart';
import 'downloads.dart';
import 'library.dart';
import 'source_session_ui.dart';
import 'sync.dart';

class Settings extends StatefulWidget {
  const Settings(
    this.library,
    this.logout,
    this.extras,
    this.release, {
    super.key,
  });
  final Library library;
  final AppRelease release;
  final Future<void> Function() logout;
  final Widget Function(Library)? extras;
  @override
  State<Settings> createState() => _SettingsState();
}

class _SettingsState extends State<Settings> {
  Json? adult;
  Library get library => widget.library;

  @override
  void initState() {
    super.initState();
    if (!library.bridge.family && library.user['admin'] == true) loadAdult();
  }

  Future<void> accessChanged() async {
    await loadAdult();
    await library.load();
  }

  Future<void> loadAdult() async {
    try {
      final data = await library.bridge.call('adultStatus');
      if (mounted && data is Json) setState(() => adult = data);
    } catch (_) {
      // Fall back to the build-time channel when status cannot be read.
    }
  }

  bool get family =>
      adult?['family'] == true ||
      adult?['channel'] == 'family' ||
      library.bridge.family;

  static const _qualityChoices = [0, 360, 480, 540, 720, 1080, 1440, 2160];
  static const _speedChoices = [.5, .75, 1.0, 1.25, 1.5, 1.75, 2.0, 2.5, 3.0];
  int get _playbackQuality {
    final value = library.value('preference', 'quality')?['value'];
    if (value is num &&
        value.isFinite &&
        _qualityChoices.contains(value.toInt())) {
      return value.toInt();
    }
    return 0;
  }

  double get _playbackSpeed {
    final value = library.value('preference', 'speed')?['value'];
    if (value is num && value.isFinite) {
      final speed = value.toDouble();
      if (_speedChoices.contains(speed)) return speed;
    }
    return 1.0;
  }

  String _qualityLabel(int quality) =>
      quality == 0 ? '自动（最高可用）' : '${quality}P';
  Future<void> _pickQuality() async {
    final current = _playbackQuality;
    final picked = await showModalBottomSheet<int>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      builder: (sheetContext) => ListView(
        shrinkWrap: true,
        children: [
          for (final quality in _qualityChoices)
            ListTile(
              title: Text(_qualityLabel(quality)),
              trailing: quality == current ? const Icon(Icons.check) : null,
              onTap: () => Navigator.pop(sheetContext, quality),
            ),
        ],
      ),
    );
    if (picked == null || !mounted) return;
    try {
      await library.preference('quality', picked);
      if (mounted) setState(() {});
    } catch (e) {
      if (!mounted) return;
      feedbackMessage(context, e);
    }
  }

  Future<void> _pickSpeed() async {
    final current = _playbackSpeed;
    final picked = await showModalBottomSheet<double>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      builder: (sheetContext) => ListView(
        shrinkWrap: true,
        children: [
          for (final speed in _speedChoices)
            ListTile(
              title: Text('$speed×'),
              trailing: speed == current ? const Icon(Icons.check) : null,
              onTap: () => Navigator.pop(sheetContext, speed),
            ),
        ],
      ),
    );
    if (picked == null || !mounted) return;
    try {
      await library.preference('speed', picked);
      if (mounted) setState(() {});
    } catch (e) {
      if (!mounted) return;
      feedbackMessage(context, e);
    }
  }

  Future<void> _pickVolume(String label, {bool restricted = false}) async {
    var volume = library.defaultVolume(restricted: restricted);
    final picked = await showModalBottomSheet<int>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      builder: (context) => StatefulBuilder(
        builder: (context, update) => Padding(
          padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text('$label · $volume%'),
              Slider(
                value: volume.toDouble(),
                max: 100,
                divisions: 100,
                semanticFormatterCallback: (value) =>
                    '$label ${value.round()}%',
                onChanged: (value) => update(() => volume = value.round()),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(context, volume),
                child: const Text('保存默认音量'),
              ),
            ],
          ),
        ),
      ),
    );
    if (picked == null || !mounted) return;
    try {
      await library.preference(
        restricted ? Library.restrictedVolumeKey : Library.defaultVolumeKey,
        picked,
      );
      if (mounted) setState(() {});
    } catch (error) {
      if (mounted) feedbackMessage(context, error);
    }
  }

  Widget destination(
    BuildContext context,
    IconData icon,
    String title,
    Widget page,
  ) => ListTile(
    leading: Icon(icon),
    title: Text(title),
    trailing: const Icon(Icons.chevron_right),
    onTap: () =>
        Navigator.push(context, MaterialPageRoute(builder: (_) => page)),
  );

  @override
  Widget build(BuildContext context) {
    final admin = library.user['admin'] == true;
    final familyLabel = family ? ' · 家庭版' : '';
    return Scaffold(
      appBar: AppBar(title: const Text('我的')),
      body: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          ListTile(
            contentPadding: const EdgeInsets.all(16),
            tileColor: Theme.of(context).colorScheme.surfaceContainer,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(10),
              side: BorderSide(
                color: Theme.of(context).colorScheme.outlineVariant,
              ),
            ),
            leading: const CircleAvatar(
              backgroundColor: accent,
              foregroundColor: Colors.black,
              child: Icon(Icons.person_rounded),
            ),
            title: Text(
              library.user['name'],
              style: Theme.of(context).textTheme.titleLarge,
            ),
            subtitle: Text('${admin ? '本机管理员' : '本机用户'}$familyLabel'),
          ),
          const SectionHeading('外观'),
          SwitchListTile(
            secondary: const Icon(Icons.light_mode_outlined),
            title: const Text('浅色模式'),
            value: library.light,
            onChanged: (on) async {
              try {
                await library.preference('theme', on ? 'light' : 'dark');
              } catch (e) {
                if (context.mounted) feedbackMessage(context, e);
              }
            },
          ),
          const SectionHeading('播放偏好'),
          ListTile(
            leading: const Icon(Icons.high_quality_outlined),
            title: const Text('默认清晰度'),
            subtitle: Text(_qualityLabel(_playbackQuality)),
            trailing: const Icon(Icons.chevron_right),
            onTap: _pickQuality,
          ),
          ListTile(
            leading: const Icon(Icons.speed_rounded),
            title: const Text('默认倍速'),
            subtitle: Text('$_playbackSpeed×'),
            trailing: const Icon(Icons.chevron_right),
            onTap: _pickSpeed,
          ),
          ListTile(
            leading: const Icon(Icons.volume_up_outlined),
            title: Text(family ? '默认音量' : '常规站源默认音量'),
            subtitle: Text('${library.defaultVolume()}%'),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => _pickVolume(family ? '默认音量' : '常规站源默认音量'),
          ),
          if (!family)
            ListTile(
              leading: const Icon(Icons.volume_up_outlined),
              title: const Text('限制级站源默认音量'),
              subtitle: Text('${library.defaultVolume(restricted: true)}%'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => _pickVolume('限制级站源默认音量', restricted: true),
            ),
          const SectionHeading('站源与设备'),
          if (admin)
            ListTile(
              leading: const Icon(Icons.hub_outlined),
              title: const Text('站源管理'),
              subtitle: Text(family ? '影视模块' : '影视模块与站源仓库'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => Navigator.push(
                context,
                MaterialPageRoute(builder: (_) => _Sources(library)),
              ),
            ),
          if (library.user['download'] == true ||
              library.sources.any((s) => s['offline'] == true))
            destination(
              context,
              Icons.download_outlined,
              '离线下载',
              Downloads(library),
            ),
          destination(context, Icons.sync_rounded, '局域网同步', SyncPage(library)),
          if (admin) ...[
            destination(
              context,
              Icons.manage_accounts_outlined,
              '账号与权限',
              Accounts(library),
            ),
            destination(
              context,
              Icons.storage_rounded,
              '存储与缓存',
              CachePage(library),
            ),
            ListTile(
              leading: const Icon(Icons.route_outlined),
              title: const Text('网络代理'),
              subtitle: const Text('代理配置与连通性测试'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => Navigator.push(
                context,
                MaterialPageRoute(builder: (_) => _ProxyPage(library)),
              ),
            ),
          ],
          if (admin && !family && adult != null)
            _AdultSection(
              bridge: library.bridge,
              status: adult!,
              onChanged: accessChanged,
            ),
          if (widget.extras != null) widget.extras!(library),
          const Divider(height: 32),
          destination(
            context,
            Icons.info_outline,
            '关于 Playlet',
            AboutPlaylet(widget.release),
          ),
          ListTile(
            leading: const Icon(Icons.logout),
            title: const Text('退出登录'),
            onTap: () async {
              try {
                await widget.logout();
              } catch (e) {
                if (context.mounted) feedbackMessage(context, e);
              }
            },
          ),
        ],
      ),
    );
  }
}

List<int>? _versionTriple(dynamic value) {
  final parts = '${value ?? ''}'.split('.');
  if (parts.length != 3) return null;
  final numbers = parts.map(int.tryParse).toList(growable: false);
  if (numbers.any((n) => n == null || n < 0)) return null;
  return numbers.cast<int>();
}

bool _isNewerVersion(dynamic candidate, dynamic current) {
  final a = _versionTriple(candidate), b = _versionTriple(current);
  if (a == null || b == null) return false;
  for (var i = 0; i < 3; i++) {
    if (a[i] != b[i]) return a[i] > b[i];
  }
  return false;
}

String _batchLabel(Json item) => switch (item['status']) {
  'install' => '安装并启用',
  'update' => item['enable'] == true ? '更新并启用' : '更新',
  'enable' => '启用',
  _ => '跳过',
};

String _batchKey(Json item) => '${item['repositoryId']}/${item['id']}';

bool _sameModulePermissions(dynamic expected, dynamic actual) {
  final declared = (expected as List? ?? []).map((value) => '$value').toList()
    ..sort();
  final verified = (actual as List? ?? []).map((value) => '$value').toList()
    ..sort();
  return listEquals(declared, verified);
}

Json _moduleRequest(Json item) {
  final repo = '${item['repositoryId'] ?? item['repo'] ?? ''}';
  return {'source': item['id'], if (repo.isNotEmpty) 'repo': repo};
}

class _AdultTag extends StatelessWidget {
  const _AdultTag();
  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: colors.errorContainer,
        borderRadius: BorderRadius.circular(6),
      ),
      child: Text(
        '限制级',
        style: TextStyle(
          fontSize: 11,
          fontWeight: FontWeight.w700,
          color: colors.onErrorContainer,
        ),
      ),
    );
  }
}

class _SourceTag extends StatelessWidget {
  const _SourceTag(this.label);
  final String label;
  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Container(
      margin: const EdgeInsets.only(left: 6),
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: colors.secondaryContainer,
        borderRadius: BorderRadius.circular(6),
      ),
      child: Text(
        label,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
          fontSize: 11,
          fontWeight: FontWeight.w600,
          color: colors.onSecondaryContainer,
        ),
      ),
    );
  }
}

class _DisabledTag extends StatelessWidget {
  const _DisabledTag();
  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return Container(
      margin: const EdgeInsets.only(left: 6),
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: colors.surfaceContainerHighest,
        borderRadius: BorderRadius.circular(6),
      ),
      child: Text(
        '已停用',
        style: TextStyle(
          fontSize: 11,
          fontWeight: FontWeight.w700,
          color: colors.onSurfaceVariant,
        ),
      ),
    );
  }
}

String? _storeOrigin(Json item) {
  final origin = '${item['origin'] ?? ''}';
  final repository = '${item['repositoryName'] ?? ''}';
  if (origin == 'bundled') return '内置';
  if (origin == 'official') return '官方';
  if (origin == 'zip') return 'ZIP';
  if (origin == 'custom' || repository.isNotEmpty) {
    return repository.isNotEmpty ? repository : '自定义';
  }
  if (item['bundled'] == true) return '内置';
  return null;
}

String? _installedOrigin(Json source, Map<String, Json> storeById) {
  final info = storeById['${source['id']}'];
  return _storeOrigin({...source, ...?info});
}

bool _adultItemVisible(Json item, bool adultVisible) =>
    item['adult'] != true || adultVisible;

String _storeSubtitle(Json item) => [
  '${item['id']}',
  'v${item['version'] ?? ''}',
  if (item['installed'] == true) '已安装 ${item['installedVersion'] ?? ''}'.trim(),
  if (item['updateAvailable'] == true) '可更新',
  if (item['disabled'] == true) '已停用',
  if ('${item['error'] ?? ''}'.isNotEmpty) '${item['error']}',
].where((part) => part.isNotEmpty).join(' · ');

class _Sources extends StatefulWidget {
  const _Sources(this.library);
  final Library library;
  @override
  State<_Sources> createState() => _SourcesState();
}

class _SourcesState extends State<_Sources> {
  bool busy = false;
  String? progress;
  List<Json> modules = [];
  List<Json> storeItems = [];
  List<Json> repositories = [];
  List<String> warnings = [];
  Map<String, Json> storeById = {};
  bool family = true;
  List<Json> customSources = [];
  bool adultUnlocked = false;
  Object? error;
  Library get library => widget.library;
  Core get bridge => library.bridge;
  bool get adultVisible => !family && adultUnlocked;

  @override
  void initState() {
    super.initState();
    run(() => refresh());
  }

  Future<void> refresh({bool force = false}) async {
    await library.load();
    final adult = bridge.family
        ? <String, dynamic>{'family': true}
        : await bridge.call('adultStatus') as Json;
    final familyChannel =
        adult['family'] == true ||
        adult['channel'] == 'family' ||
        bridge.family;
    final custom = familyChannel
        ? <Json>[]
        : (await bridge.call('customSources') as List? ?? [])
              .whereType<Json>()
              .toList();
    final store =
        await bridge.call(force ? 'refreshCatalog' : 'moduleStore') as Json;
    final installed = items(await bridge.call('modules'));
    final storeList = items(store)
        .where(
          (item) =>
              (!familyChannel || item['repositoryId'] == 'official') &&
              _adultItemVisible(
                item,
                !familyChannel && adult['unlocked'] == true,
              ),
        )
        .toList();
    if (!mounted) return;
    setState(() {
      family = familyChannel;
      customSources = custom;
      adultUnlocked = adult['unlocked'] == true;
      storeItems = storeList;
      storeById = {for (final item in storeList) '${item['id']}': item};
      repositories = (store['repositories'] as List? ?? [])
          .whereType<Json>()
          .toList();
      warnings = (store['warnings'] as List? ?? [])
          .map((warning) => '$warning')
          .toList();
      modules = installed;
    });
  }

  Future<void> restoreBundled() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: const Text('恢复内置站源'),
        content: const Text('已移除或停用的内置站源将重新安装并启用，已安装的第三方模块不受影响。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: const Text('恢复'),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    await bridge.call('restoreBundledModules');
    await refresh();
    if (mounted) {
      ScaffoldMessenger.of(context)
          .showSnackBar(const SnackBar(content: Text('已恢复内置站源')));
    }
  }

  Future<void> toggleModule(Json source, bool enabled) async {
    await bridge.call(enabled ? 'enableModule' : 'disableModule', {
      'source': source['id'],
    });
    await refresh();
  }

  Future<void> run(Future<void> Function() operation) async {
    if (busy) return;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await operation();
    } catch (e) {
      error = e;
    } finally {
      if (mounted) {
        setState(() {
          busy = false;
          progress = null;
        });
      }
    }
  }

  Future<List<Json>> loadStore() async {
    final store = await bridge.call('moduleStore') as Json;
    final List<Json> list = items(store)
        .where(
          (item) =>
              _adultItemVisible(item, adultVisible) &&
              (!family || item['repositoryId'] == 'official'),
        )
        .toList();
    if (mounted) {
      setState(() {
        storeItems = list;
        storeById = {for (final item in list) '${item['id']}': item};
        repositories = (store['repositories'] as List? ?? [])
            .whereType<Json>()
            .toList();
        warnings = (store['warnings'] as List? ?? [])
            .map((warning) => '$warning')
            .toList();
      });
    }
    if (list.isEmpty) {
      throw CoreError(
        warnings.isNotEmpty ? warnings.join('\n') : '模块商店暂无可用模块',
        null,
      );
    }
    return list;
  }

  Future<void> install(bool local) async {
    Json request;
    List<dynamic>? selectedHosts;
    if (local) {
      final files = await FilePicker.pickFiles(
        type: FileType.custom,
        allowedExtensions: ['zip'],
      );
      if (files.isEmpty || !mounted) return;
      final size = await files.single.length();
      if (size != null && (size == 0 || size > 4 << 20)) {
        throw CoreError('请选择不超过 4 MiB 的 ZIP', null);
      }
      request = {'zip': base64Encode(await files.single.readAsBytes())};
    } else {
      final store = await loadStore();
      if (!mounted) return;
      final selected = await showModalBottomSheet<Json>(
        context: context,
        showDragHandle: true,
        useSafeArea: true,
        builder: (context) => ListView(
          children: [
            const ListTile(title: Text('选择模块商店条目')),
            for (final warning in warnings)
              ListTile(
                leading: const Icon(Icons.warning_amber_outlined),
                title: Text(warning),
              ),
            for (final m in store)
              ListTile(
                title: Row(
                  children: [
                    Flexible(child: Text(m['name'] ?? m['id'])),
                    if (m['adult'] == true) ...[
                      const SizedBox(width: 6),
                      const _AdultTag(),
                    ],
                    if (m['updateAvailable'] == true) const _SourceTag('可更新'),
                    if (m['disabled'] == true) const _SourceTag('已停用'),
                    if (_storeOrigin(m) case final origin?) _SourceTag(origin),
                  ],
                ),
                subtitle: Text(_storeSubtitle(m)),
                onTap: () => Navigator.pop(context, m),
              ),
          ],
        ),
      );
      if (selected == null) return;
      selectedHosts = selected['hosts'] is List
          ? selected['hosts'] as List
          : null;
      request = _moduleRequest(selected);
    }
    if (!mounted) return;
    final Json preview = await bridge.call('prepareModule', request) as Json;
    if (!mounted) return;
    if (!_adultItemVisible(preview, adultVisible)) {
      throw CoreError('请先解锁限制级站源', null);
    }
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (_) => _ModuleReview(
        preview,
        local: local,
        hosts: preview['hosts'] is List
            ? preview['hosts'] as List
            : selectedHosts,
      ),
    );
    if (confirmed != true) return;
    try {
      await bridge.call('installModule', {'token': preview['token']});
    } finally {
      await refresh();
    }
  }

  Future<void> installAll() async {
    Set<String>? retry;
    do {
      retry = await installBatch(retry);
    } while (mounted && retry != null);
  }

  Future<Set<String>?> installBatch(Set<String>? retry) async {
    final store = await loadStore();
    if (!mounted) return null;
    final current = {
      for (final item in items(await bridge.call('modules'))) item['id']: item,
    };
    if (!mounted) return null;
    final available = repositories
        .where(
          (repo) =>
              repo['enabled'] == true && (!family || repo['id'] == 'official'),
        )
        .toList();
    final repoIds = available.map((repo) => repo['id']).toSet();
    final plan = <Json>[];
    for (final item in store) {
      if (!repoIds.contains(item['repositoryId']) ||
          (retry != null && !retry.contains(_batchKey(item)))) {
        continue;
      }
      final installed = current[item['id']];
      final hasModule = item['installed'] == true || installed != null;
      final version = installed?['version'] ?? item['installedVersion'];
      final update =
          item['updateAvailable'] == true ||
          _isNewerVersion(item['version'], version);
      final enable =
          hasModule &&
          (item['disabled'] == true || installed?['enabled'] == false);
      String status = 'skip';
      if (!hasModule) {
        status = 'install';
      } else if (update) {
        status = 'update';
      } else if (enable) {
        status = 'enable';
      }
      plan.add({
        ...item,
        'status': status,
        'current': version,
        'enable': enable,
      });
    }
    if (plan.isEmpty) {
      feedbackMessage(context, '当前仓库没有可批量处理的站源');
      return null;
    }
    final confirmed = await showDialog<List<Json>>(
      context: context,
      builder: (_) => _BatchInstallDialog(
        plan: plan,
        repositories: available,
        retry: retry != null,
      ),
    );
    if (confirmed == null || !mounted) return null;
    final pending = confirmed.where((m) => m['status'] != 'skip').toList();
    var installedCount = 0, updatedCount = 0, enabledCount = 0;
    final failures = <String, String>{};
    final completed = <String>[];
    for (var i = 0; i < pending.length; i++) {
      final m = pending[i];
      final name = '${m['name'] ?? m['id']}';
      if (!mounted) return null;
      setState(() => progress = '正在处理 $name（${i + 1}/${pending.length}）…');
      try {
        if (m['status'] != 'enable') {
          final Json preview =
              await bridge.call('prepareModule', _moduleRequest(m)) as Json;
          if (_batchKey(preview) != _batchKey(m) ||
              preview['version'] != m['version'] ||
              (preview['adult'] == true) != (m['adult'] == true) ||
              !['sha256', 'manifestSha256'].every(
                (key) => '${m[key] ?? ''}'.isEmpty || preview[key] == m[key],
              ) ||
              !_sameModulePermissions(m['hosts'], preview['hosts']) ||
              !_sameModulePermissions(
                m['capabilities'],
                preview['capabilities'],
              )) {
            throw CoreError('模块信息已变化，请刷新商店后重新确认', null);
          }
          if ('${preview['token'] ?? ''}'.isEmpty) {
            throw CoreError('模块预览缺少安装令牌', null);
          }
          await bridge.call('installModule', {'token': preview['token']});
          if (m['status'] == 'update') {
            updatedCount++;
          } else {
            installedCount++;
          }
        }
        if (m['enable'] == true) {
          await bridge.call('enableModule', {
            'source': m['id'],
            'repositoryId': m['repositoryId'],
            'version': m['status'] == 'update' ? m['version'] : m['current'],
            'adult': m['adult'] == true,
          });
          enabledCount++;
        }
        completed.add('$name · 已${_batchLabel(m)}');
      } catch (e) {
        failures[_batchKey(m)] = '$name：$e';
      }
    }
    final skipped = confirmed.length - pending.length;
    if (mounted) setState(() => progress = null);
    await refresh();
    if (!mounted) return null;
    final summary =
        '安装 $installedCount 个，更新 $updatedCount 个，启用 $enabledCount 个，跳过 $skipped 个，失败 ${failures.length} 个。';
    final retryFailed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        scrollable: true,
        title: Text(failures.isEmpty ? '站源处理完成' : '部分站源处理失败'),
        content: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(summary),
            for (final result in completed) Text(result),
            for (final failure in failures.values) Text(failure),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('关闭'),
          ),
          if (failures.isNotEmpty)
            FilledButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('重试失败项'),
            ),
        ],
      ),
    );
    return retryFailed == true ? failures.keys.toSet() : null;
  }

  Future<void> verifySource(Json source) async {
    final ok = await showSourceVerificationDialog(
      context,
      library.bridge,
      '${source['id']}',
    );
    if (ok == true && mounted) {
      feedbackMessage(context, '已保存 ${source['name'] ?? source['id']} 的验证会话');
    }
  }

  Future<void> exportModule(Json source) async {
    final data =
        await bridge.call('exportModule', {'source': source['id']}) as Json;
    final filename = '${data['filename'] ?? '${source['id']}.zip'}';
    final saved = await FilePicker.saveFile(
      fileName: filename,
      bytes: base64Decode('${data['zip'] ?? ''}'),
      mimeType: 'application/zip',
      dialogTitle: '导出 ${source['name'] ?? source['id']}',
    );
    if (saved == null || !mounted) return;
    feedbackMessage(context, '已导出 $filename');
  }

  Future<void> remove(Json source) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('移除 ${source['name']}？'),
        content: const Text('移除后，该站源的剧集将暂时无法播放。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('移除'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    if (source['endpoint'] != null) {
      await bridge.call('removeSource', {'id': source['id']});
    } else {
      await bridge.call('uninstallModule', {'source': source['id']});
    }
    await refresh();
  }

  Future<void> addMacCMS() async {
    final changed = await showDialog<bool>(
      context: context,
      builder: (_) => _RepositoryForm(
        macCMS: true,
        onSubmit: (name, endpoint) async {
          try {
            await bridge.call('addSource', {
              'name': name,
              'endpoint': endpoint,
            });
            return null;
          } catch (e) {
            return '$e';
          }
        },
      ),
    );
    if (changed == true) await refresh();
  }

  Widget _sourceTile(Json s) {
    final id = '${s['id']}';
    final isModule = modules.any((m) => m['id'] == id);
    final custom = !family && s['endpoint'] != null;
    final enabled = s['enabled'] != false;
    final origin = _installedOrigin(s, storeById);
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Row(
        children: [
          Flexible(child: Text(s['name'] ?? id)),
          if (s['adult'] == true) ...[
            const SizedBox(width: 6),
            const _AdultTag(),
          ],
          if (isModule && !enabled) ...[
            const SizedBox(width: 6),
            const _DisabledTag(),
          ],
          if (custom)
            const _SourceTag('MacCMS')
          else if (origin != null)
            _SourceTag(origin),
        ],
      ),
      subtitle: Text(
        [
          id,
          s['version'],
          if (custom) s['endpoint'],
          if (s['offline'] == true) '允许离线',
          if (s['available'] == false) '不可用',
          s['error'],
        ].nonNulls.where((v) => v != '').join(' · '),
      ),
      trailing: isModule || custom
          ? Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (isModule)
                  Semantics(
                    label: '${enabled ? '停用' : '启用'} ${s['name'] ?? id}',
                    toggled: enabled,
                    child: Switch(
                      value: enabled,
                      onChanged: busy
                          ? null
                          : (value) => run(() => toggleModule(s, value)),
                    ),
                  ),
                if (!family && isModule)
                  IconButton(
                    tooltip: '导出 ${s['name'] ?? id}',
                    onPressed: busy ? null : () => run(() => exportModule(s)),
                    icon: const Icon(Icons.ios_share_outlined),
                  ),
                if (!family && SourceSessionVerifier.needsVerification(id))
                  IconButton(
                    tooltip: '官网验证 ${s['name'] ?? id}',
                    onPressed: busy ? null : () => verifySource(s),
                    icon: const Icon(Icons.verified_user_outlined),
                  ),
                IconButton(
                  tooltip: '移除 ${s['name'] ?? id}',
                  onPressed: busy ? null : () => run(() => remove(s)),
                  icon: const Icon(Icons.delete_outline),
                ),
              ],
            )
          : null,
    );
  }

  @override
  Widget build(BuildContext context) {
    final installed = {
      for (final s in library.sources)
        if (_adultItemVisible(s, adultVisible)) '${s['id']}': s,
      if (!family)
        for (final s in customSources)
          '${s['id']}': {...?library.source('${s['id']}'), ...s},
      for (final m in modules)
        if (_adultItemVisible(m, adultVisible))
          '${m['id']}': {...?library.source('${m['id']}'), ...m},
    };
    final updates = storeItems
        .where((m) => m['updateAvailable'] == true)
        .length;
    return Scaffold(
      appBar: AppBar(
        title: Text('站源管理${family ? ' · 家庭版' : ''}'),
        actions: [
          IconButton(
            tooltip: '刷新',
            onPressed: busy ? null : () => run(() => refresh(force: true)),
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            FilledButton.icon(
              onPressed: busy ? null : () => run(() => install(false)),
              icon: const Icon(Icons.extension_outlined),
              label: Text(updates > 0 ? '从商店安装或更新（$updates 个可更新）' : '从商店安装或更新'),
            ),
            const SizedBox(height: 8),
            FilledButton.tonalIcon(
              onPressed: busy ? null : () => run(installAll),
              icon: const Icon(Icons.download_for_offline_outlined),
              label: const Text('批量安装、更新或启用站源'),
            ),
            const SizedBox(height: 4),
            TextButton.icon(
              onPressed: busy ? null : () => run(restoreBundled),
              icon: const Icon(Icons.restore),
              label: const Text('恢复内置站源'),
            ),
            if (!family)
              ListTile(
                contentPadding: EdgeInsets.zero,
                leading: const Icon(Icons.inventory_2_outlined),
                title: const Text('我的站源仓库'),
                subtitle: Text(
                  '${repositories.where((r) => r['enabled'] == true).length} 个已启用',
                ),
                trailing: const Icon(Icons.chevron_right),
                onTap: busy
                    ? null
                    : () async {
                        await Navigator.of(context).push(
                          MaterialPageRoute<void>(
                            builder: (_) => _Repositories(bridge),
                          ),
                        );
                        if (mounted) await run(() => refresh(force: true));
                      },
              ),
            if (!family)
              Wrap(
                alignment: WrapAlignment.spaceEvenly,
                children: [
                  TextButton.icon(
                    onPressed: busy ? null : () => run(() => install(true)),
                    icon: const Icon(Icons.folder_zip_outlined),
                    label: const Text('导入 ZIP'),
                  ),
                  TextButton.icon(
                    onPressed: busy ? null : () => run(addMacCMS),
                    icon: const Icon(Icons.add_link),
                    label: const Text('添加 MacCMS'),
                  ),
                ],
              ),
            if (busy && ModalRoute.isCurrentOf(context) == true) ...[
              const LinearProgressIndicator(),
              if (progress != null)
                Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: Text(
                    progress!,
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ),
            ],
            for (final warning in warnings)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(
                  warning,
                  style: Theme.of(context).textTheme.bodySmall,
                ),
              ),
            if (error != null)
              Notice(error!, retry: () => run(() => refresh(force: true))),
            const Divider(height: 28),
            for (final s in installed.values) _sourceTile(s),
          ],
        ),
      ),
    );
  }
}

class _BatchInstallDialog extends StatefulWidget {
  const _BatchInstallDialog({
    required this.plan,
    required this.repositories,
    required this.retry,
  });
  final List<Json> plan;
  final List<Json> repositories;
  final bool retry;

  @override
  State<_BatchInstallDialog> createState() => _BatchInstallDialogState();
}

class _BatchInstallDialogState extends State<_BatchInstallDialog> {
  late final selected = {
    for (final repo in widget.repositories)
      if (widget.retry || repo['official'] == true) repo['id'],
  };

  @override
  Widget build(BuildContext context) {
    final plan = widget.plan
        .where((item) => selected.contains(item['repositoryId']))
        .toList();
    final pending = plan.where((item) => item['status'] != 'skip').toList();
    final installs = pending.where((m) => m['status'] == 'install').length;
    final updates = pending.where((m) => m['status'] == 'update').length;
    final enables = pending.where((m) => m['enable'] == true).length;
    final skipped = plan.length - pending.length;
    return AlertDialog(
      scrollable: true,
      title: Text(widget.retry ? '重试失败项' : '批量处理站源'),
      content: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          for (final repo in widget.repositories)
            CheckboxListTile(
              contentPadding: EdgeInsets.zero,
              dense: true,
              title: Text('${repo['name'] ?? repo['id']}'),
              value: selected.contains(repo['id']),
              onChanged: (value) => setState(() {
                if (value == true) {
                  selected.add(repo['id']);
                } else {
                  selected.remove(repo['id']);
                }
              }),
            ),
          Text(
            '安装 $installs 个，更新 $updates 个，启用已安装站源 $enables 个，跳过 $skipped 个。',
          ),
          for (final item in plan)
            ListTile(
              dense: true,
              contentPadding: EdgeInsets.zero,
              title: Text(
                '${item['name'] ?? item['id']} ${item['status'] == 'enable' ? item['current'] : item['version'] ?? ''}',
              ),
              subtitle: Text(
                [
                  item['repositoryName'] ?? item['repositoryId'],
                  if (item['adult'] == true) '限制级',
                  if (item['status'] != 'skip')
                    ...(item['hosts'] as List? ?? []),
                  if (item['status'] != 'skip')
                    ...(item['capabilities'] as List? ?? []),
                ].join(' · '),
              ),
              trailing: Text(_batchLabel(item)),
            ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: pending.isEmpty
              ? null
              : () => Navigator.pop(context, plan),
          child: const Text('确认批量处理'),
        ),
      ],
    );
  }
}

class _ModuleReview extends StatefulWidget {
  const _ModuleReview(this.preview, {required this.local, this.hosts});
  final Json preview;
  final bool local;
  final List<dynamic>? hosts;
  @override
  State<_ModuleReview> createState() => _ModuleReviewState();
}

class _ModuleReviewState extends State<_ModuleReview> {
  String describe(dynamic value) {
    if (value is Map) {
      return [
        '模式 ${value['mode']} · 最多 ${value['max']} 个',
        '来源 ${describe(value['sources'])}',
        '已启用 ${describe(value['active'])}',
        value['httpsOnly'] == true ? '仅 HTTPS' : '允许非 HTTPS',
        if (value['includeSubdomains'] == true) '包括子域名',
      ].join('\n');
    }
    if (value is List) return value.isEmpty ? '无' : value.join('、');
    return '${value ?? '无'}';
  }

  @override
  Widget build(BuildContext context) {
    final p = widget.preview;
    final hosts = widget.hosts;
    final description = '${p['description'] ?? ''}';
    final changelog = '${p['changelog'] ?? ''}';
    final sha256 = '${p['sha256'] ?? ''}';
    return AlertDialog(
      scrollable: true,
      title: const Text('确认安装模块'),
      content: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            '${p['name']} · ${p['id']}\n版本 ${p['version']}${(p['previous'] ?? '') != '' ? '（替换 ${p['previous']}）' : ''}',
          ),
          if (p['adult'] == true) const _AdultTag(),
          if (description.isNotEmpty) ...[
            const SizedBox(height: 10),
            Text(description),
          ],
          const SizedBox(height: 14),
          SelectableText(
            [
              if (hosts != null && hosts.isNotEmpty) '请求域名\n${describe(hosts)}',
              '模块能力\n${describe(p['capabilities'])}',
              if (sha256.isNotEmpty) 'SHA-256\n$sha256',
            ].join('\n\n'),
          ),
          if (changelog.isNotEmpty) ...[
            const SizedBox(height: 14),
            Text('更新说明\n$changelog'),
          ],
          const SizedBox(height: 14),
          Text(
            '${widget.local ? '本地包未经商店校验。' : '商店校验无法证明发布者身份。'}第三方脚本会访问网络，预览可能未列出全部子域名。请核实来源、代码、授权与请求范围后再安装。',
          ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('取消'),
        ),
        FilledButton(
          onPressed: () => Navigator.pop(context, true),
          child: const Text('信任并安装'),
        ),
      ],
    );
  }
}

class _Repositories extends StatefulWidget {
  const _Repositories(this.bridge);
  final Core bridge;
  @override
  State<_Repositories> createState() => _RepositoriesState();
}

class _RepositoriesState extends State<_Repositories> {
  List<Json> repositories = [];
  Object? error;
  bool busy = false;

  @override
  void initState() {
    super.initState();
    load();
  }

  Future<void> load() async {
    try {
      final data = await widget.bridge.call('moduleRepositories') as Json;
      if (mounted) {
        setState(() {
          repositories = items(data);
          error = null;
        });
      }
    } catch (e) {
      if (mounted) setState(() => error = e);
    }
  }

  Future<Json> call(String action, Json params) async =>
      await widget.bridge.call(action, params) as Json;

  Future<void> act(Future<Json> Function() request) async {
    if (busy) return;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      final data = await request();
      if (mounted) setState(() => repositories = items(data));
    } catch (e) {
      if (mounted) setState(() => error = e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> add() async {
    final changed = await showDialog<bool>(
      context: context,
      builder: (_) => _RepositoryForm(
        onSubmit: (name, url) async {
          try {
            await widget.bridge.call('addModuleRepository', {
              'name': name,
              'url': url,
            });
            return null;
          } catch (e) {
            return '$e';
          }
        },
      ),
    );
    if (changed == true) await load();
  }

  Future<void> remove(Json repo) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('删除仓库 “${repo['name']}”？'),
        content: const Text('已安装的模块会保留，只移除仓库配置。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('删除'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await act(() => call('removeModuleRepository', {'source': repo['id']}));
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('我的站源仓库'),
      actions: [
        IconButton(
          tooltip: '刷新仓库',
          onPressed: busy ? null : load,
          icon: const Icon(Icons.refresh),
        ),
      ],
    ),
    floatingActionButton: FloatingActionButton.extended(
      onPressed: busy ? null : add,
      icon: const Icon(Icons.add),
      label: const Text('添加仓库'),
    ),
    body: SafeArea(
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
        children: [
          if (error != null) Notice(error!, retry: load),
          for (final repo in repositories)
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Row(
                children: [
                  Flexible(child: Text('${repo['name'] ?? repo['id']}')),
                  if (repo['official'] == true) const _SourceTag('官方'),
                ],
              ),
              subtitle: Text('${repo['url'] ?? ''}'),
              trailing: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Semantics(
                    label:
                        '${repo['enabled'] == true ? '停用' : '启用'} ${repo['name'] ?? repo['id']}',
                    toggled: repo['enabled'] == true,
                    child: Switch(
                      value: repo['enabled'] == true,
                      onChanged: busy
                          ? null
                          : (value) => act(
                              () => call('setModuleRepositoryEnabled', {
                                'source': repo['id'],
                                'enabled': value,
                              }),
                            ),
                    ),
                  ),
                  if (repo['official'] != true)
                    IconButton(
                      tooltip: '删除 ${repo['name']}',
                      onPressed: busy ? null : () => remove(repo),
                      icon: const Icon(Icons.delete_outline),
                    ),
                ],
              ),
            ),
          const SizedBox(height: 12),
          Text(
            '关闭官方仓库后仅显示自定义仓库与内置模块。请仅添加可信的站源目录，模块文件按 SHA-256 校验。单个仓库不可达时不会影响其他仓库。',
            style: Theme.of(context).textTheme.bodySmall,
          ),
        ],
      ),
    ),
  );
}

class _RepositoryForm extends StatefulWidget {
  const _RepositoryForm({required this.onSubmit, this.macCMS = false});
  final bool macCMS;
  final Future<String?> Function(String name, String url) onSubmit;
  @override
  State<_RepositoryForm> createState() => _RepositoryFormState();
}

class _RepositoryFormState extends State<_RepositoryForm> {
  String name = '', url = '';
  String get nameLabel => widget.macCMS ? '站源名称' : '仓库名称';
  String get urlLabel => widget.macCMS ? '接口地址' : '索引地址';
  String? error;
  bool busy = false;

  Future<void> submit() async {
    if (busy) return;
    final cleanName = name.trim(), cleanUrl = url.trim();
    if (cleanName.isEmpty) {
      setState(() => error = '请填写$nameLabel');
      return;
    }
    final parsed = Uri.tryParse(cleanUrl);
    if (parsed == null ||
        !(parsed.scheme == 'http' || parsed.scheme == 'https') ||
        parsed.host.isEmpty) {
      setState(() => error = '请填写以 http:// 或 https:// 开头的$urlLabel');
      return;
    }
    setState(() {
      busy = true;
      error = null;
    });
    final failure = await widget.onSubmit(cleanName, cleanUrl);
    if (!mounted) return;
    if (failure != null) {
      setState(() {
        busy = false;
        error = failure;
      });
      return;
    }
    Navigator.pop(context, true);
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    scrollable: true,
    title: Text(widget.macCMS ? '添加 MacCMS' : '添加站源仓库'),
    content: Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        TextField(
          decoration: InputDecoration(labelText: nameLabel),
          onChanged: (v) => setState(() => name = v),
        ),
        const SizedBox(height: 12),
        TextField(
          keyboardType: TextInputType.url,
          decoration: InputDecoration(
            labelText: urlLabel,
            hintText: widget.macCMS
                ? 'https://example.org/api.php/provide/vod/'
                : 'https://example.org/modules/index.json',
          ),
          onChanged: (v) => setState(() => url = v),
        ),
        if (error != null) ...[
          const SizedBox(height: 10),
          Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ],
      ],
    ),
    actions: [
      TextButton(
        onPressed: busy ? null : () => Navigator.pop(context),
        child: const Text('取消'),
      ),
      FilledButton(onPressed: busy ? null : submit, child: const Text('添加')),
    ],
  );
}

class _AdultSection extends StatefulWidget {
  const _AdultSection({
    required this.bridge,
    required this.status,
    required this.onChanged,
  });
  final Core bridge;
  final Json status;
  final Future<void> Function() onChanged;
  @override
  State<_AdultSection> createState() => _AdultSectionState();
}

class _AdultSectionState extends State<_AdultSection> {
  bool busy = false;
  Object? error;
  bool get configured => widget.status['configured'] == true;
  bool get unlocked => widget.status['unlocked'] == true;

  Future<void> run(Future<void> Function() operation) async {
    if (busy) return;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await operation();
    } catch (e) {
      if (mounted) setState(() => error = e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> setup() async {
    final data = await showDialog<Json>(
      context: context,
      builder: (_) =>
          const _AdultPinDialog(title: '设置限制级 PIN', actionLabel: '保存 PIN'),
    );
    if (data == null || !mounted) return;
    await run(() async {
      await widget.bridge.call('adultSetup', data);
      await widget.onChanged();
    });
  }

  Future<void> unlock() async {
    final data = await showDialog<Json>(
      context: context,
      builder: (_) =>
          const _AdultPinDialog(title: '解锁限制级站源', actionLabel: '解锁'),
    );
    if (data == null || !mounted) return;
    await run(() async {
      await widget.bridge.call('adultUnlock', data);
      await widget.onChanged();
    });
  }

  Future<void> lock() async {
    await run(() async {
      await widget.bridge.call('adultLock');
      await widget.onChanged();
    });
  }

  Widget _action() {
    if (!configured) {
      return FilledButton.tonal(
        onPressed: busy ? null : setup,
        child: const Text('设置 PIN'),
      );
    }
    if (!unlocked) {
      return FilledButton.tonal(
        onPressed: busy ? null : unlock,
        child: const Text('解锁'),
      );
    }
    return FilledButton.tonal(
      onPressed: busy ? null : lock,
      child: const Text('锁定'),
    );
  }

  @override
  Widget build(BuildContext context) {
    final label = !configured
        ? '未设置 PIN'
        : unlocked
        ? '已解锁'
        : '已锁定';
    return Card(
      child: Column(
        children: [
          ListTile(
            leading: const Icon(Icons.shield_outlined),
            title: const Text('限制级站源'),
            subtitle: Text('个人版 · $label'),
            trailing: _action(),
          ),
          if (unlocked)
            const Padding(
              padding: EdgeInsets.fromLTRB(16, 0, 16, 12),
              child: Align(
                alignment: Alignment.centerLeft,
                child: Text('已解锁，可前往站源管理查看限制级模块。'),
              ),
            ),
          if (error != null)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
              child: Notice(error!, retry: () => run(widget.onChanged)),
            ),
        ],
      ),
    );
  }
}

class _AdultPinDialog extends StatefulWidget {
  const _AdultPinDialog({required this.title, required this.actionLabel});
  final String title;
  final String actionLabel;
  @override
  State<_AdultPinDialog> createState() => _AdultPinDialogState();
}

class _AdultPinDialogState extends State<_AdultPinDialog> {
  final pin = TextEditingController();
  bool agree = false;
  String? error;

  @override
  void dispose() {
    pin.dispose();
    super.dispose();
  }

  void submit() {
    final value = pin.text.trim();
    if (!RegExp(r'^\d{4,12}$').hasMatch(value)) {
      setState(() => error = 'PIN 需为 4–12 位数字');
      return;
    }
    if (!agree) {
      setState(() => error = '请先确认已满 18 周岁');
      return;
    }
    Navigator.pop(context, <String, dynamic>{'pin': value, 'confirm18': true});
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    scrollable: true,
    title: Text(widget.title),
    content: Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        TextField(
          controller: pin,
          keyboardType: TextInputType.number,
          obscureText: true,
          decoration: const InputDecoration(labelText: 'PIN（4–12 位数字）'),
        ),
        CheckboxListTile(
          contentPadding: EdgeInsets.zero,
          title: const Text('我已满 18 周岁'),
          value: agree,
          onChanged: (value) => setState(() => agree = value == true),
        ),
        if (error != null) ...[
          const SizedBox(height: 8),
          Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ],
      ],
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.pop(context),
        child: const Text('取消'),
      ),
      FilledButton(onPressed: submit, child: Text(widget.actionLabel)),
    ],
  );
}

class _ProxyPage extends StatefulWidget {
  const _ProxyPage(this.library);
  final Library library;
  @override
  State<_ProxyPage> createState() => _ProxyPageState();
}

class _ProxyPageState extends State<_ProxyPage> {
  Json state = const {'profiles': [], 'default': '', 'routes': {}};
  bool loaded = false;
  bool busy = false;
  Object? error;
  Map<String, Json> tests = {};

  Library get library => widget.library;
  Core get bridge => library.bridge;
  List<Json> get profiles =>
      (state['profiles'] as List? ?? []).whereType<Json>().toList();
  String get defaultId => '${state['default'] ?? ''}';
  Map<String, String> get routes => {
    for (final entry in (state['routes'] as Map? ?? {}).entries)
      '${entry.key}': '${entry.value}',
  };

  @override
  void initState() {
    super.initState();
    load();
  }

  Future<void> load() async {
    try {
      final data = await bridge.call('proxyState') as Json;
      if (mounted) {
        setState(() {
          state = data;
          loaded = true;
          error = null;
        });
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          loaded = true;
          error = e;
        });
      }
    }
  }

  Future<void> run(Future<void> Function() operation) async {
    if (busy) return;
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await operation();
    } catch (e) {
      if (mounted) setState(() => error = e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Future<void> applyState(Future<dynamic> Function() request) async {
    await run(() async {
      final data = await request();
      if (data is Json && mounted) {
        setState(() {
          state = data['state'] is Json ? data['state'] as Json : data;
        });
      }
    });
  }

  Future<void> edit([Json? profile]) async {
    final changed = await showDialog<bool>(
      context: context,
      builder: (_) => _ProxyForm(
        profile: profile,
        onSubmit: (params) async {
          try {
            await bridge.call('saveProxy', params);
            return null;
          } catch (e) {
            return '$e';
          }
        },
      ),
    );
    if (changed == true) await load();
  }

  Future<void> delete(Json profile) async {
    final name = '${profile['name'] ?? profile['id']}';
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('删除代理 “$name”？'),
        content: const Text('删除后，使用该代理的站源将恢复跟随默认。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('删除'),
          ),
        ],
      ),
    );
    if (ok != true || !mounted) return;
    await applyState(() => bridge.call('deleteProxy', {'id': profile['id']}));
    if (mounted) setState(() => tests.remove('${profile['id']}'));
  }

  Future<void> setDefault(String id) =>
      applyState(() => bridge.call('setDefaultProxy', {'id': id}));

  Future<void> setRoute(String source, String route) => applyState(
    () => bridge.call('setSourceProxy', {'source': source, 'route': route}),
  );

  Future<void> test(Json profile) async {
    final id = '${profile['id']}';
    await run(() async {
      final data = await bridge.call('testProxy', {'id': id}) as Json;
      final result = data['result'] is Json
          ? data['result'] as Json
          : <String, dynamic>{};
      if (mounted) setState(() => tests[id] = result);
    });
  }

  List<String> get sourceIds {
    final ids = <String>{
      for (final s in library.sources)
        if ('${s['id'] ?? ''}'.isNotEmpty) '${s['id']}',
      ...routes.keys,
    };
    return ids.toList()..sort();
  }

  String sourceName(String id) =>
      library.sources
          .where((s) => '${s['id']}' == id)
          .map((s) => '${s['name'] ?? id}')
          .firstOrNull ??
      id;

  String _resultLine(Json result) {
    final latency = '${result['latencyMs'] ?? 0} ms';
    if (result['ok'] == true) {
      return [
        '测试成功',
        latency,
        if (result['status'] != null && '${result['status']}' != '0')
          'HTTP ${result['status']}',
        if ('${result['ip'] ?? ''}'.isNotEmpty) 'IP ${result['ip']}',
      ].join(' · ');
    }
    return [
      '测试失败',
      latency,
      if ('${result['error'] ?? ''}'.isNotEmpty) '${result['error']}',
    ].join(' · ');
  }

  Widget _profileCard(Json profile) {
    final id = '${profile['id']}';
    final name = '${profile['name'] ?? id}';
    final protocol = '${profile['protocol'] ?? 'http'}';
    final host = '${profile['host'] ?? ''}';
    final port = profile['port'];
    final username = '${profile['username'] ?? ''}';
    final auth = profile['hasAuth'] == true ? '已保存认证' : '';
    final result = tests[id];
    final isDefault = defaultId == id;
    final colors = Theme.of(context).colorScheme;
    return Card(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 12, 8, 8),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Flexible(
                  child: Text(
                    name,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                if (isDefault) const _SourceTag('默认'),
              ],
            ),
            const SizedBox(height: 4),
            Text('$protocol://$host:${port ?? ''}'),
            if (username.isNotEmpty || auth.isNotEmpty)
              Text(
                [
                  if (username.isNotEmpty) username,
                  if (auth.isNotEmpty) auth,
                ].join(' · '),
                style: Theme.of(context).textTheme.bodySmall,
              ),
            if (result != null)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(
                  _resultLine(result),
                  style: TextStyle(
                    color: result['ok'] == true ? colors.primary : colors.error,
                  ),
                ),
              ),
            Row(
              children: [
                IconButton(
                  tooltip: '测试 $name',
                  onPressed: busy ? null : () => test(profile),
                  icon: const Icon(Icons.speed),
                ),
                IconButton(
                  tooltip: '设为默认 $name',
                  onPressed: busy || isDefault ? null : () => setDefault(id),
                  icon: const Icon(Icons.star_outline),
                ),
                IconButton(
                  tooltip: '编辑 $name',
                  onPressed: busy ? null : () => edit(profile),
                  icon: const Icon(Icons.edit_outlined),
                ),
                IconButton(
                  tooltip: '删除 $name',
                  onPressed: busy ? null : () => delete(profile),
                  icon: const Icon(Icons.delete_outline),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final currentProfiles = {for (final p in profiles) '${p['id']}'};
    return Scaffold(
      appBar: AppBar(
        title: const Text('网络代理'),
        actions: [
          IconButton(
            tooltip: '刷新代理',
            onPressed: busy ? null : load,
            icon: const Icon(Icons.refresh),
          ),
        ],
      ),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            const Text('默认代理与按站源分流设置。空默认配置表示直连，站源可按需覆盖。'),
            const SizedBox(height: 12),
            if (!loaded) const LinearProgressIndicator(),
            if (error != null) Notice(error!, retry: load),
            FilledButton.icon(
              onPressed: busy ? null : () => edit(),
              icon: const Icon(Icons.add),
              label: const Text('添加代理'),
            ),
            ListTile(
              contentPadding: EdgeInsets.zero,
              leading: const Icon(Icons.swap_horiz),
              title: const Text('默认代理'),
              trailing: DropdownButton<String>(
                value: currentProfiles.contains(defaultId) ? defaultId : '',
                onChanged: busy ? null : (value) => setDefault(value ?? ''),
                items: [
                  const DropdownMenuItem(value: '', child: Text('直连')),
                  for (final profile in profiles)
                    DropdownMenuItem(
                      value: '${profile['id']}',
                      child: Text('${profile['name'] ?? profile['id']}'),
                    ),
                ],
              ),
            ),
            if (defaultId.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Text(
                  '当前默认：${profiles.where((p) => '${p['id']}' == defaultId).map((p) => '${p['name'] ?? p['id']}').firstOrNull ?? defaultId}',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
              ),
            if (loaded && profiles.isEmpty)
              const Padding(
                padding: EdgeInsets.symmetric(vertical: 12),
                child: Text('尚未添加代理配置，默认直连。'),
              ),
            for (final profile in profiles) _profileCard(profile),
            const Divider(height: 32),
            Text('按站源分流', style: Theme.of(context).textTheme.titleMedium),
            if (sourceIds.isEmpty)
              const Padding(
                padding: EdgeInsets.symmetric(vertical: 12),
                child: Text('暂无可用站源'),
              ),
            for (final id in sourceIds)
              Builder(
                builder: (context) {
                  final route = routes[id] ?? 'inherit';
                  final validRoute =
                      route == 'inherit' ||
                      route == 'direct' ||
                      currentProfiles.contains(
                        route.startsWith('profile:')
                            ? route.substring('profile:'.length)
                            : '',
                      );
                  return ListTile(
                    contentPadding: EdgeInsets.zero,
                    title: Text(sourceName(id)),
                    subtitle: Text(id),
                    trailing: DropdownButton<String>(
                      value: validRoute ? route : 'inherit',
                      onChanged: busy
                          ? null
                          : (value) => setRoute(id, value ?? 'inherit'),
                      items: [
                        const DropdownMenuItem(
                          value: 'inherit',
                          child: Text('跟随默认'),
                        ),
                        const DropdownMenuItem(
                          value: 'direct',
                          child: Text('直连'),
                        ),
                        for (final profile in profiles)
                          DropdownMenuItem(
                            value: 'profile:${profile['id']}',
                            child: Text(
                              '代理：${profile['name'] ?? profile['id']}',
                            ),
                          ),
                      ],
                    ),
                  );
                },
              ),
            if (defaultId.isNotEmpty && !currentProfiles.contains(defaultId))
              Text('默认代理配置已失效', style: TextStyle(color: colors.error)),
          ],
        ),
      ),
    );
  }
}

class _ProxyForm extends StatefulWidget {
  const _ProxyForm({this.profile, required this.onSubmit});
  final Json? profile;
  final Future<String?> Function(Json params) onSubmit;
  @override
  State<_ProxyForm> createState() => _ProxyFormState();
}

class _ProxyFormState extends State<_ProxyForm> {
  static const protocols = ['http', 'https', 'socks5', 'socks4'];
  late final TextEditingController name;
  late final TextEditingController host;
  late final TextEditingController port;
  late final TextEditingController username;
  late final TextEditingController password;
  late String protocol;
  String? error;
  bool busy = false;

  @override
  void initState() {
    super.initState();
    final profile = widget.profile;
    name = TextEditingController(text: '${profile?['name'] ?? ''}');
    host = TextEditingController(text: '${profile?['host'] ?? ''}');
    port = TextEditingController(text: '${profile?['port'] ?? ''}');
    username = TextEditingController(text: '${profile?['username'] ?? ''}');
    password = TextEditingController();
    final saved = '${profile?['protocol'] ?? 'http'}';
    protocol = protocols.contains(saved) ? saved : 'http';
  }

  @override
  void dispose() {
    name.dispose();
    host.dispose();
    port.dispose();
    username.dispose();
    password.dispose();
    super.dispose();
  }

  Future<void> submit() async {
    if (busy) return;
    final cleanHost = host.text.trim();
    final portNumber = int.tryParse(port.text.trim());
    if (cleanHost.isEmpty) {
      setState(() => error = '请填写代理主机');
      return;
    }
    if (portNumber == null || portNumber < 1 || portNumber > 65535) {
      setState(() => error = '端口需为 1–65535');
      return;
    }
    final editing = widget.profile != null;
    final params = <String, dynamic>{
      if (editing) 'id': widget.profile!['id'],
      'name': name.text.trim(),
      'protocol': protocol,
      'host': cleanHost,
      'port': portNumber,
      'username': username.text.trim(),
      if (!editing || password.text.isNotEmpty) 'password': password.text,
    };
    setState(() {
      busy = true;
      error = null;
    });
    final failure = await widget.onSubmit(params);
    if (!mounted) return;
    if (failure != null) {
      setState(() {
        busy = false;
        error = failure;
      });
      return;
    }
    Navigator.pop(context, true);
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    scrollable: true,
    title: Text(widget.profile == null ? '添加代理' : '编辑代理'),
    content: Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        TextField(
          controller: name,
          decoration: const InputDecoration(labelText: '名称'),
        ),
        const SizedBox(height: 12),
        DropdownButtonFormField<String>(
          initialValue: protocol,
          decoration: const InputDecoration(labelText: '协议'),
          items: [
            for (final item in protocols)
              DropdownMenuItem(value: item, child: Text(item)),
          ],
          onChanged: busy
              ? null
              : (value) => setState(() => protocol = value ?? 'http'),
        ),
        const SizedBox(height: 12),
        TextField(
          controller: host,
          decoration: const InputDecoration(labelText: '主机'),
        ),
        const SizedBox(height: 12),
        TextField(
          controller: port,
          keyboardType: TextInputType.number,
          decoration: const InputDecoration(labelText: '端口'),
        ),
        const SizedBox(height: 12),
        TextField(
          controller: username,
          decoration: const InputDecoration(labelText: '用户名（可选）'),
        ),
        const SizedBox(height: 12),
        TextField(
          controller: password,
          obscureText: true,
          decoration: InputDecoration(
            labelText: '密码（可选）',
            hintText: widget.profile == null ? '不填则无密码认证' : '留空保留原密码',
          ),
        ),
        if (error != null) ...[
          const SizedBox(height: 8),
          Text(
            error!,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
        ],
      ],
    ),
    actions: [
      TextButton(
        onPressed: busy ? null : () => Navigator.pop(context),
        child: const Text('取消'),
      ),
      FilledButton(onPressed: busy ? null : submit, child: const Text('保存')),
    ],
  );
}
