import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../core/core.dart';
import 'brand.dart';
import 'library.dart';

class SyncPage extends StatefulWidget {
  const SyncPage(this.library, {super.key});
  final Library library;
  @override
  State<SyncPage> createState() => _SyncPageState();
}

class _SyncPageState extends State<SyncPage> {
  final input = TextEditingController();
  late final library = widget.library;
  Timer? timer;
  Json data = {};
  bool busy = false, confirmed = false, starting = false;
  int revision = 0;
  Object? error;
  String get state => data['state'] ?? 'idle';
  bool get active => const {
    'waiting',
    'connecting',
    'confirm',
    'transferring',
  }.contains(state);

  @override
  void initState() {
    super.initState();
    request('syncStatus');
  }

  Future<void> cancel() async {
    try {
      await library.bridge.call('syncCancel');
    } catch (_) {
      // The session may have already ended.
    }
  }

  @override
  void dispose() {
    timer?.cancel();
    input.dispose();
    if (active && !starting) cancel();
    super.dispose();
  }

  Future<void> request(String action) async {
    final id = ++revision;
    timer?.cancel();
    final begin = action == 'syncStart' || action == 'syncJoin';
    if (action != 'syncStatus') {
      FocusScope.of(context).unfocus();
      setState(() {
        busy = true;
        starting = begin;
        error = null;
      });
    }
    try {
      final response = await library.bridge.call(action, {
        if (action == 'syncJoin') 'code': input.text.trim(),
      });
      if (id != revision) return;
      if (!mounted) {
        if (begin) await cancel();
        return;
      }
      if (begin || action == 'syncCancel') {
        confirmed = false;
        input.clear();
      }
      if (action == 'syncConfirm') confirmed = true;
      final oldState = state;
      data = response is Json ? response : {};
      error = null;
      if (state == 'done' && oldState != 'done') await library.reload();
    } catch (e) {
      if (id != revision) return;
      error = e;
    }
    if (!mounted || id != revision) return;
    setState(() => busy = starting = false);
    if (active) {
      timer = Timer(const Duration(seconds: 1), () => request('syncStatus'));
    }
  }

  Future<void> copy(String code) async {
    try {
      await Clipboard.setData(ClipboardData(text: code));
      if (mounted) feedbackMessage(context, '配对码已复制，请仅发送给自己的设备');
    } catch (_) {
      if (mounted) feedbackMessage(context, '复制失败，请长按配对码手动复制');
    }
  }

  @override
  Widget build(BuildContext context) {
    final code = '${data['code'] ?? ''}', check = '${data['check'] ?? ''}';
    final expiry = number(data['expires']);
    final remaining = expiry - DateTime.now().millisecondsSinceEpoch;
    final expired = expiry > 0 && remaining <= 0;
    final label =
        const {
          'waiting': '等待另一台设备加入',
          'connecting': '正在连接另一台设备',
          'confirm': '核对安全码',
          'transferring': '正在同步片库',
          'done': '同步完成',
          'failed': '配对失败',
        }[state] ??
        '在两台设备间同步';
    return Scaffold(
      appBar: AppBar(title: const Text('局域网同步')),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(20),
          children: [
            Card(
              margin: EdgeInsets.zero,
              child: Padding(
                padding: const EdgeInsets.all(20),
                child: Column(
                  children: [
                    Icon(
                      state == 'done'
                          ? Icons.check_circle_outline
                          : Icons.devices_rounded,
                      size: 40,
                      color: Theme.of(context).colorScheme.primary,
                    ),
                    const SizedBox(height: 14),
                    Text(
                      label,
                      style: Theme.of(context).textTheme.titleLarge,
                      textAlign: TextAlign.center,
                    ),
                    const SizedBox(height: 8),
                    if (!active)
                      const Text(
                        '两台设备需连接同一局域网。收藏、追剧、观看进度和偏好会双向合并，保留最近的修改。',
                        textAlign: TextAlign.center,
                        style: TextStyle(height: 1.6),
                      ),
                    if (state == 'waiting' && code.isNotEmpty) ...[
                      const Text('请在另一台设备输入下方一次性配对码'),
                      const SizedBox(height: 14),
                      SelectableText(
                        code,
                        style: const TextStyle(
                          fontFamily: 'monospace',
                          height: 1.4,
                        ),
                      ),
                      TextButton.icon(
                        onPressed: expired ? null : () => copy(code),
                        icon: const Icon(Icons.copy_rounded),
                        label: const Text('复制配对码'),
                      ),
                    ],
                    if (state == 'confirm') ...[
                      if (check.isNotEmpty)
                        Padding(
                          padding: const EdgeInsets.symmetric(vertical: 18),
                          child: SelectableText(
                            check,
                            textAlign: TextAlign.center,
                            style: Theme.of(context).textTheme.headlineMedium
                                ?.copyWith(
                                  letterSpacing: 4,
                                  fontWeight: FontWeight.bold,
                                ),
                          ),
                        ),
                      Text(
                        confirmed
                            ? '已确认，等待另一台设备确认'
                            : '请在两台设备核对安全码。完全一致后，分别确认同步。若不一致，请取消配对。',
                        textAlign: TextAlign.center,
                      ),
                      const SizedBox(height: 14),
                      FilledButton(
                        onPressed: busy || confirmed || expired || check.isEmpty
                            ? null
                            : () => request('syncConfirm'),
                        child: const Text('安全码一致，确认同步'),
                      ),
                    ],
                    if (active && expiry > 0)
                      Padding(
                        padding: const EdgeInsets.only(top: 12),
                        child: Text(
                          expired ? '配对码已过期' : '有效时间 ${clock(remaining)}',
                        ),
                      ),
                    if (state == 'failed')
                      Text(
                        data['error'] ?? '请检查网络后重新配对',
                        style: TextStyle(
                          color: Theme.of(context).colorScheme.error,
                        ),
                      ),
                  ],
                ),
              ),
            ),
            if (error != null)
              Notice(
                error!,
                retry: () => state == 'done'
                    ? library
                          .reload()
                          .then((_) {
                            if (mounted) setState(() => error = null);
                          })
                          .catchError((Object e) {
                            if (mounted) setState(() => error = e);
                          })
                    : request('syncStatus'),
              ),
            const SizedBox(height: 20),
            if (busy) const LinearProgressIndicator(),
            if (active)
              OutlinedButton(
                onPressed: busy ? null : () => request('syncCancel'),
                child: const Text('取消同步'),
              )
            else ...[
              FilledButton.icon(
                onPressed: busy ? null : () => request('syncStart'),
                icon: const Icon(Icons.add_link_rounded),
                label: Text(state == 'failed' ? '重新发起同步' : '发起同步'),
              ),
              const Padding(
                padding: EdgeInsets.symmetric(vertical: 20),
                child: Text('已有配对码？', textAlign: TextAlign.center),
              ),
              TextField(
                controller: input,
                enabled: !busy,
                maxLines: 3,
                minLines: 1,
                autocorrect: false,
                enableSuggestions: false,
                decoration: const InputDecoration(labelText: '输入配对码'),
                onChanged: (_) => setState(() {}),
              ),
              const SizedBox(height: 12),
              OutlinedButton.icon(
                onPressed: busy || input.text.trim().isEmpty
                    ? null
                    : () => request('syncJoin'),
                icon: const Icon(Icons.link),
                label: const Text('加入同步'),
              ),
            ],
            const SizedBox(height: 16),
            Text(
              '离开此页将取消未完成的配对。口令、站源凭据和离线视频不会同步。',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ],
        ),
      ),
    );
  }
}
