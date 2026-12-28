import 'package:flutter/material.dart';

import '../core/core.dart';
import 'brand.dart';
import 'library.dart';

class Accounts extends StatefulWidget {
  const Accounts(this.library, {super.key});
  final Library library;
  @override
  State<Accounts> createState() => _AccountsState();
}

class _AccountsState extends State<Accounts> {
  Library get library => widget.library;
  late Future<dynamic> users = library.bridge.call('users');
  bool busy = false;

  void refresh() => setState(() => users = library.bridge.call('users'));

  Future<void> edit(Json user) async {
    final self = library.user['id'] == user['id'];
    final result = await showModalBottomSheet<Json>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (_) => _Permissions(user, library.sources, self),
    );
    if (result == null || !mounted) return;
    setState(() => busy = true);
    try {
      await library.bridge.call('updateUser', result);
      if (self) {
        library.user = {...library.user, ...result};
        await library.load();
      }
      if (!mounted) return;
      if (library.user['admin'] != true) {
        Navigator.pop(context);
        return;
      }
      refresh();
      feedbackMessage(context, '权限已更新');
    } catch (e) {
      if (mounted) feedbackMessage(context, e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('账号与权限'),
      actions: [
        IconButton(
          tooltip: '刷新',
          onPressed: busy ? null : refresh,
          icon: const Icon(Icons.refresh),
        ),
      ],
    ),
    body: SafeArea(
      child: FutureBuilder(
        future: users,
        builder: (context, snapshot) {
          if (snapshot.hasError) return Notice(snapshot.error!, retry: refresh);
          if (snapshot.connectionState != ConnectionState.done) {
            return const LinearProgressIndicator();
          }
          final accounts = items(snapshot.data);
          return ListView(
            padding: const EdgeInsets.all(16),
            children: [
              const Text('管理本机账号的站源访问和下载权限。请至少保留一位可用管理员。'),
              const SizedBox(height: 14),
              if (busy) const LinearProgressIndicator(),
              if (accounts.isEmpty) const Notice('暂无账号'),
              for (final user in accounts)
                Card(
                  child: ListTile(
                    enabled: !busy && number(user['id']) > 0,
                    leading: Icon(
                      user['disabled'] == true
                          ? Icons.person_off_outlined
                          : user['admin'] == true
                          ? Icons.admin_panel_settings_outlined
                          : Icons.person_outline,
                    ),
                    title: Text(user['name'] ?? '未命名账号'),
                    subtitle: Text(
                      [
                        if (user['disabled'] == true) '已停用',
                        user['admin'] == true ? '管理员' : '普通用户',
                        if (user['download'] == true) '允许下载',
                        if (user['sources'] is List)
                          user['sources'].contains('*')
                              ? '全部站源'
                              : '${user['sources'].length} 个站源',
                      ].join(' · '),
                    ),
                    trailing: const Icon(Icons.chevron_right),
                    onTap: () => edit(user),
                  ),
                ),
            ],
          );
        },
      ),
    ),
  );
}

class _Permissions extends StatefulWidget {
  const _Permissions(this.user, this.sources, this.self);
  final Json user;
  final List<Json> sources;
  final bool self;
  @override
  State<_Permissions> createState() => _PermissionsState();
}

class _PermissionsState extends State<_Permissions> {
  late bool admin = widget.user['admin'] == true,
      disabled = widget.user['disabled'] == true,
      download = widget.user['download'] == true;
  late final selected = (widget.user['sources'] as List? ?? [])
      .whereType<String>()
      .toSet();
  late bool all = selected.remove('*');

  @override
  Widget build(BuildContext context) {
    final names = <String, String>{
      for (final id in selected) id: id,
      for (final source in widget.sources)
        if (source['id'] is String)
          source['id']: source['name'] ?? source['id'],
    };
    return SafeArea(
      child: ListView(
        shrinkWrap: true,
        padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
        children: [
          ListTile(
            title: Text(
              widget.user['name'] ?? '账号权限',
              style: Theme.of(context).textTheme.titleLarge,
            ),
            subtitle: Text(widget.self ? '当前账号' : '本机账号'),
          ),
          SwitchListTile(
            title: const Text('管理员'),
            value: admin,
            onChanged: (v) => setState(() => admin = v),
          ),
          SwitchListTile(
            title: const Text('允许下载'),
            value: download,
            onChanged: (v) => setState(() => download = v),
          ),
          SwitchListTile(
            title: const Text('停用账号'),
            value: disabled,
            onChanged: widget.self ? null : (v) => setState(() => disabled = v),
          ),
          const Divider(),
          SwitchListTile(
            title: const Text('全部站源'),
            subtitle: Text(all ? '包含以后添加的站源' : '未勾选任何站源将禁止访问全部站源'),
            value: all,
            onChanged: (v) => setState(() => all = v),
          ),
          if (!all)
            for (final s in names.entries)
              CheckboxListTile(
                title: Text(s.value),
                value: selected.contains(s.key),
                onChanged: (v) => setState(
                  () =>
                      v == true ? selected.add(s.key) : selected.remove(s.key),
                ),
              ),
          const SizedBox(height: 16),
          FilledButton(
            onPressed: () => Navigator.pop(context, <String, dynamic>{
              'id': widget.user['id'],
              'admin': admin,
              'disabled': disabled,
              'download': download,
              'sources': all ? ['*'] : selected.toList(),
            }),
            child: const Text('保存权限'),
          ),
        ],
      ),
    );
  }
}

class CachePage extends StatefulWidget {
  const CachePage(this.library, {super.key});
  final Library library;
  @override
  State<CachePage> createState() => _CachePageState();
}

class _CachePageState extends State<CachePage> {
  Core get bridge => widget.library.bridge;
  late Future<dynamic> storage = bridge.call('storage');
  bool busy = false;
  void refresh() => setState(() => storage = bridge.call('storage'));
  Future<void> clear() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('清理缓存？'),
        content: const Text('已下载的视频和观看记录会保留。'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('取消'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('确认清理'),
          ),
        ],
      ),
    );
    if (ok != true || !mounted) return;
    setState(() => busy = true);
    try {
      await bridge.call('clearCache');
      if (mounted) {
        refresh();
        feedbackMessage(context, '缓存已清理');
      }
    } catch (e) {
      if (mounted) feedbackMessage(context, e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('存储与缓存')),
    body: SafeArea(
      child: FutureBuilder(
        future: storage,
        builder: (context, snapshot) {
          if (snapshot.hasError) return Notice(snapshot.error!, retry: refresh);
          if (snapshot.connectionState != ConnectionState.done) {
            return const LinearProgressIndicator();
          }
          final data = snapshot.data is Json ? snapshot.data : {};
          return ListView(
            padding: const EdgeInsets.all(16),
            children: [
              ListTile(
                leading: const Icon(Icons.storage_rounded),
                title: const Text('设备可用空间'),
                trailing: Text(fileSize(data['freeBytes'])),
              ),
              ListTile(
                leading: const Icon(Icons.folder_outlined),
                title: const Text('缓存占用'),
                trailing: Text(fileSize(data['cacheBytes'])),
              ),
              const SizedBox(height: 16),
              FilledButton.icon(
                onPressed: busy ? null : clear,
                icon: const Icon(Icons.cleaning_services_outlined),
                label: const Text('清理缓存'),
              ),
            ],
          );
        },
      ),
    ),
  );
}
