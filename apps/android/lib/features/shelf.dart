import 'package:flutter/material.dart';

import '../core/core.dart';
import 'brand.dart';
import 'detail.dart';
import 'library.dart';

class Shelf extends StatefulWidget {
  const Shelf(this.library, {super.key});
  final Library library;
  @override
  State<Shelf> createState() => _ShelfState();
}

class _ShelfState extends State<Shelf> {
  Library get library => widget.library;
  final updates = <String, Json>{};
  bool checking = false;
  Future<void> check() async {
    setState(() => checking = true);
    int failed = 0;
    for (final record in library.records('follow').toList()) {
      final Json drama = record['value']['drama'];
      try {
        final data = await library.bridge.call('followCheck', {
          'drama': drama,
          'force': true,
        });
        if (!mounted) return;
        updates[drama['id']] = data['drama'];
      } catch (_) {
        failed++;
      }
      if (!mounted) return;
    }
    setState(() => checking = false);
    feedbackMessage(context, failed == 0 ? '已检查追剧更新' : '有 $failed 部检查失败，请稍后重试');
  }

  Future<void> change(String kind, Json drama, [Json? replacement]) async {
    try {
      if (kind == 'progress') {
        for (final record
            in library
                .records(kind)
                .where((r) => r['value']['drama']['id'] == drama['id'])
                .toList()) {
          await library.bridge.call('forget', {
            'kind': kind,
            'key': record['key'],
          });
        }
        await library.reload();
      } else {
        await library.change(
          kind,
          drama['id'],
          replacement == null ? null : {'drama': replacement},
        );
        if (kind == 'follow') updates.remove(drama['id']);
      }
    } catch (e) {
      if (mounted) feedbackMessage(context, e);
    }
  }

  Widget section(String kind, String empty) {
    final entries =
        (kind == 'progress'
                ? library.recent
                : library.records(kind).map<Json>((r) => r['value']))
            .toList();
    return ListView.builder(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      itemCount: entries.length + 1,
      itemBuilder: (context, i) {
        if (i == 0) {
          if (entries.isEmpty) {
            return Notice(empty, icon: Icons.video_library_outlined);
          }
          return kind == 'follow'
              ? Align(
                  alignment: Alignment.centerRight,
                  child: TextButton.icon(
                    onPressed: checking ? null : check,
                    icon: const Icon(Icons.sync),
                    label: Text(checking ? '检查中…' : '检查更新'),
                  ),
                )
              : const SizedBox.shrink();
        }
        final record = entries[i - 1];
        final Json drama = record['drama'];
        final updated = kind == 'follow' ? updates[drama['id']] : null;
        final count = number(updated?['episodes']);
        final hasNew = count > number(drama['episodes']);
        final duration = number(record['durationMs']);
        return Card(
          margin: const EdgeInsets.only(bottom: 8),
          clipBehavior: Clip.antiAlias,
          child: InkWell(
            onTap: () =>
                showDetail(context, library, hasNew ? updated! : drama),
            child: Row(
              children: [
                SizedBox(
                  width: 72,
                  height: 98,
                  child: Cover(
                    library,
                    drama,
                    refreshHistory: kind == 'progress',
                  ),
                ),
                const SizedBox(width: 14),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        drama['title'],
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: Theme.of(context).textTheme.titleMedium,
                      ),
                      Text(
                        library.sourceName(drama),
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                      if (kind == 'progress') ...[
                        const SizedBox(height: 5),
                        Text(
                          '第 ${record['index']} 集 · ${clock(number(record['positionMs']))}',
                        ),
                        if (duration > 0) ...[
                          const SizedBox(height: 7),
                          LinearProgressIndicator(
                            value: (number(record['positionMs']) / duration)
                                .clamp(0.0, 1.0),
                            borderRadius: BorderRadius.circular(3),
                            semanticsLabel: '观看进度',
                          ),
                        ],
                      ],
                      if (hasNew)
                        TextButton(
                          onPressed: () => change(kind, drama, updated),
                          child: Text('更新至 $count 集 · 标为已读'),
                        )
                      else if (kind == 'follow')
                        Text(
                          '共 ${drama['episodes']} 集${updated != null ? ' · 暂无更新' : ''}',
                        ),
                    ],
                  ),
                ),
                PopupMenuButton<String>(
                  tooltip: '更多操作',
                  onSelected: (_) => change(kind, drama),
                  itemBuilder: (_) => [
                    PopupMenuItem(
                      value: kind,
                      child: Text(switch (kind) {
                        'favorite' => '取消收藏',
                        'follow' => '取消追剧',
                        _ => '删除本剧记录',
                      }),
                    ),
                  ],
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) => DefaultTabController(
    length: 3,
    child: Scaffold(
      appBar: AppBar(
        title: const Text('片库'),
        actions: [VisualPrivacyToggle(library)],
        bottom: const TabBar(
          tabs: [
            Tab(text: '历史'),
            Tab(text: '收藏'),
            Tab(text: '追剧'),
          ],
        ),
      ),
      body: TabBarView(
        children: [
          section('progress', '观看过的剧集会出现在这里'),
          section('favorite', '在剧集详情中收藏喜欢的作品'),
          section('follow', '追剧后可在这里检查更新'),
        ],
      ),
    ),
  );
}
