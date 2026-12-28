import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../core/core.dart';
import 'brand.dart';
import 'library.dart';
import 'player.dart';

Future<void> _startBackgroundDownloads() async {
  if (!Platform.isAndroid) return;
  try {
    await const MethodChannel('app.playlet/background')
        .invokeMethod<void>('downloads');
  } catch (_) {
    // The core can still download while the app is open.
  }
}

Future<void> queueDownloads(
  BuildContext context,
  Library library,
  Json drama,
  List<Json> chapters,
) async {
  if (library.source(drama['source'] ?? '')?['offline'] != true) return;
  final selected = <int>{};
  final eligible = [
    for (final (i, c) in chapters.indexed)
      if ((c['id'] ?? '') != '') i,
  ];
  final entries = await showModalBottomSheet<List<Json>>(
    context: context,
    showDragHandle: true,
    useSafeArea: true,
    isScrollControlled: true,
    builder: (context) => StatefulBuilder(
      builder: (context, update) {
        final all = selected.length == eligible.length;
        return SafeArea(
          child: SizedBox(
            height: MediaQuery.sizeOf(context).height * .65,
            child: Column(
              children: [
                ListTile(
                  title: const Text('选择下载分集'),
                  subtitle: Text(
                    '${library.sourceName(drama)} · 自动清晰度${eligible.length > 500 ? ' · 每次最多 500 集' : ''}',
                  ),
                  trailing: TextButton(
                    onPressed: () => update(() {
                      final clear = all || selected.length == 500;
                      selected.clear();
                      if (!clear) selected.addAll(eligible.take(500));
                    }),
                    child: Text(
                      all || selected.length == 500
                          ? '取消全选'
                          : eligible.length > 500
                          ? '前 500 集'
                          : '全选',
                    ),
                  ),
                ),
                Expanded(
                  child: ListView.builder(
                    itemCount: eligible.length,
                    itemBuilder: (context, n) {
                      final i = eligible[n];
                      return CheckboxListTile(
                        value: selected.contains(i),
                        title: Text(chapters[i]['title'] ?? '第 ${i + 1} 集'),
                        onChanged:
                            selected.length >= 500 && !selected.contains(i)
                            ? null
                            : (v) => update(
                                () => v == true
                                    ? selected.add(i)
                                    : selected.remove(i),
                              ),
                      );
                    },
                  ),
                ),
                Padding(
                  padding: const EdgeInsets.all(16),
                  child: SizedBox(
                    width: double.infinity,
                    child: FilledButton.icon(
                      icon: const Icon(Icons.download_rounded),
                      label: Text('加入下载队列 · ${selected.length} 集'),
                      onPressed: selected.isEmpty
                          ? null
                          : () => Navigator.pop(context, <Json>[
                              for (final i in eligible)
                                if (selected.contains(i))
                                  {'chapter': chapters[i], 'index': i + 1},
                            ]),
                    ),
                  ),
                ),
              ],
            ),
          ),
        );
      },
    ),
  );
  if (entries == null) return;
  try {
    await library.bridge.call('enqueueDownloads', {
      'drama': drama,
      'entries': entries,
      'quality': 0,
    });
    await _startBackgroundDownloads();
    if (context.mounted) feedbackMessage(context, '已加入下载队列，可在「我的 · 离线下载」查看');
  } catch (e) {
    if (context.mounted) feedbackMessage(context, e);
  }
}

class Downloads extends StatefulWidget {
  const Downloads(this.library, {super.key});
  final Library library;
  @override
  State<Downloads> createState() => _DownloadsState();
}

class _DownloadsState extends State<Downloads> {
  List<Json>? jobs;
  Object? error;
  Timer? timer;
  int revision = 0;
  bool busy = false;
  Library get library => widget.library;

  @override
  void initState() {
    super.initState();
    refresh();
  }

  @override
  void dispose() {
    timer?.cancel();
    super.dispose();
  }

  Future<void> refresh() async {
    timer?.cancel();
    final id = ++revision;
    try {
      final result = await library.bridge.call('downloads');
      if (!mounted || id != revision) return;
      final list = result is Map ? result['jobs'] : null;
      setState(() {
        jobs = list is List ? list.whereType<Json>().toList() : [];
        error = null;
      });
      if (jobs!.any(
        (j) => const {'queued', 'downloading', 'removing'}.contains(j['state']),
      )) {
        timer = Timer(const Duration(seconds: 2), refresh);
      }
    } catch (e) {
      if (mounted && id == revision) setState(() => error = e);
    }
  }

  Future<void> control(Json job, String command) async {
    if (command == 'remove') {
      final ok = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('移除下载？'),
          content: const Text('本集的离线文件也会删除，观看进度将保留。'),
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
      if (!mounted || ok != true) return;
    }
    setState(() => busy = true);
    try {
      await library.bridge.call('controlDownloads', {
        'jobId': job['id'],
        'command': command,
      });
      if (command == 'resume') await _startBackgroundDownloads();
      if (mounted) await refresh();
    } catch (e) {
      if (mounted) feedbackMessage(context, e);
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  Widget row(Json job) {
    final state = job['state'];
    final label =
        const {
          'queued': '等待下载',
          'downloading': '下载中',
          'failed': '下载失败',
          'paused': '已暂停',
          'completed': '已完成',
          'removing': '移除中',
        }[state] ??
        '状态未知';
    final drama = job['drama'] is Json
        ? job['drama'] as Json
        : <String, dynamic>{};
    final chapter = job['chapter'] is Json
        ? job['chapter'] as Json
        : <String, dynamic>{};
    final index = number(job['index']);
    final done = state == 'completed';
    final progress = (double.tryParse('${job['progress']}') ?? 0).clamp(
      0.0,
      1.0,
    );
    final active = state == 'queued' || state == 'downloading';
    final editable = !busy && job['id'] != null && state != 'removing';
    final playable =
        done &&
        index > 0 &&
        (drama['id'] ?? '') != '' &&
        (chapter['id'] ?? '') != '';
    void play() => Navigator.push(
      context,
      MaterialPageRoute(
        builder: (_) => Player(
          library: library,
          drama: drama,
          chapters: [chapter],
          index: index,
          offline: true,
          positionMs: number(
            library.value('progress', chapter['id'])?['positionMs'],
          ),
        ),
      ),
    );
    return Card(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(14, 12, 8, 8),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            ListTile(
              contentPadding: EdgeInsets.zero,
              onTap: playable ? play : null,
              leading: Icon(
                done ? Icons.download_done_rounded : Icons.downloading_rounded,
                color: Theme.of(context).colorScheme.primary,
              ),
              title: Text(
                drama['title'] ?? '未知剧集',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
              subtitle: Text(
                '${library.sourceName(drama)} · ${chapter['title'] ?? '第 $index 集'}',
              ),
              trailing: playable
                  ? IconButton(
                      tooltip: '离线播放',
                      onPressed: play,
                      icon: const Icon(Icons.play_circle_fill_rounded),
                    )
                  : null,
            ),
            if (!done)
              LinearProgressIndicator(
                value: progress,
                borderRadius: BorderRadius.circular(6),
              ),
            if ((job['error'] ?? '') != '')
              Text(
                '${job['error']}',
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            Row(
              children: [
                Expanded(
                  child: Text(
                    [
                      label,
                      if (!done) '${(progress * 100).round()}%',
                      if (job['bytes'] != null) fileSize(job['bytes']),
                      if (number(job['total']) > 0 && !done)
                        '/ ${fileSize(job['total'])}',
                    ].join('  '),
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ),
                if (active || state == 'paused' || state == 'failed')
                  TextButton(
                    onPressed: editable
                        ? () => control(job, active ? 'pause' : 'resume')
                        : null,
                    child: Text(
                      active
                          ? '暂停'
                          : state == 'failed'
                          ? '重试'
                          : '恢复',
                    ),
                  ),
                IconButton(
                  tooltip: '移除',
                  onPressed: editable ? () => control(job, 'remove') : null,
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
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('离线下载'),
      actions: [
        IconButton(
          tooltip: '刷新',
          onPressed: busy ? null : refresh,
          icon: const Icon(Icons.refresh),
        ),
      ],
    ),
    body: SafeArea(
      child: Column(
        children: [
          if (error != null) Notice(error!, retry: refresh),
          if (jobs == null && error == null) const LinearProgressIndicator(),
          if (jobs?.isEmpty == true)
            const Notice(
              '暂无下载，请在支持离线的剧集详情页选择分集',
              icon: Icons.download_outlined,
            ),
          Expanded(
            child: ListView.builder(
              padding: const EdgeInsets.all(12),
              itemCount: jobs?.length ?? 0,
              itemBuilder: (_, i) => row(jobs![i]),
            ),
          ),
        ],
      ),
    ),
  );
}
