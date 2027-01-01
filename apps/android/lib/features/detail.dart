import 'package:flutter/material.dart';

import '../core/core.dart';
import '../core/source_session.dart';
import 'brand.dart';
import 'downloads.dart';
import 'library.dart';
import 'player.dart';
import 'source_session_ui.dart';

Future<void> showDetail(BuildContext context, Library library, Json drama) =>
    Navigator.push<void>(
      context,
      MaterialPageRoute(builder: (_) => _Detail(library, drama)),
    );

class _Detail extends StatefulWidget {
  const _Detail(this.library, this.drama);
  final Library library;
  final Json drama;
  @override
  State<_Detail> createState() => _DetailState();
}

class _DetailState extends State<_Detail> {
  Library get library => widget.library;
  late Future<dynamic> detail = load();
  Future<dynamic> load() =>
      library.bridge.call('detail', {'drama': widget.drama});
  bool changing = false;
  Future<void> play(Json drama, List<Json> chapters, int index) async {
    final positionMs = number(
      library.value('progress', chapters[index - 1]['id'])?['positionMs'],
    );
    await Navigator.push(
      context,
      MaterialPageRoute(
        builder: (_) => Player(
          library: library,
          drama: drama,
          chapters: chapters,
          index: index,
          positionMs: positionMs,
        ),
      ),
    );
    if (!mounted) return;
    try {
      await library.reload();
    } catch (e) {
      if (mounted) feedbackMessage(context, e);
    }
  }

  Widget action(
    Json drama,
    String kind,
    IconData icon,
    IconData selected,
    String label,
  ) {
    final saved = library.value(kind, drama['id']) != null;
    return TextButton.icon(
      onPressed: changing
          ? null
          : () async {
              setState(() => changing = true);
              try {
                await library.change(
                  kind,
                  drama['id'],
                  saved ? null : {'drama': drama},
                );
              } catch (e) {
                if (mounted) feedbackMessage(context, e);
              } finally {
                if (mounted) setState(() => changing = false);
              }
            },
      icon: Icon(saved ? selected : icon),
      label: Text('${saved ? '已' : ''}$label'),
    );
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: Text(library.sourceName(widget.drama)),
      actions: [VisualPrivacyToggle(library)],
    ),
    body: SafeArea(
      child: FutureBuilder(
        future: detail,
        builder: (context, snapshot) {
          if (snapshot.hasError) {
            final sourceId = '${widget.drama['source'] ?? ''}';
            return ListView(
              children: [
                Notice(
                  snapshot.error!,
                  retry: () => setState(() => detail = load()),
                ),
                if (SourceSessionVerifier.isChallenge(snapshot.error!) &&
                    SourceSessionVerifier.needsVerification(sourceId))
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: OutlinedButton.icon(
                      onPressed: () async {
                        final ok = await showSourceVerificationDialog(
                          context,
                          library.bridge,
                          sourceId,
                        );
                        if (ok && mounted) {
                          setState(() => detail = load());
                        }
                      },
                      icon: const Icon(Icons.verified_user_outlined),
                      label: const Text('验证 SupJav 官网'),
                    ),
                  ),
              ],
            );
          }
          if (!snapshot.hasData) {
            return const Center(child: CircularProgressIndicator());
          }
          final data = snapshot.data;
          final Json drama = data['drama'] ?? widget.drama;
          final chapters = (data['chapters'] as List? ?? []).cast<Json>();
          return ListenableBuilder(
            listenable: library,
            builder: (context, _) {
              final progress = library.resume(drama);
              final resume =
                  chapters.indexWhere(
                    (c) => c['id'] == progress?['chapterId'],
                  ) +
                  1;
              final tags = [
                drama['category'],
                ...?drama['tags'] as List?,
                if (chapters.isNotEmpty)
                  '共 ${chapters.length} 集'
                else if (number(drama['episodes']) > 0)
                  '共 ${drama['episodes']} 集',
              ].nonNulls.where((e) => e != '').toSet();
              final compact = MediaQuery.sizeOf(context).width < 380;
              return CustomScrollView(
                slivers: [
                  SliverPadding(
                    padding: const EdgeInsets.fromLTRB(18, 8, 18, 12),
                    sliver: SliverList.list(
                      children: [
                        Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            ClipRRect(
                              borderRadius: BorderRadius.circular(8),
                              child: SizedBox(
                                width: compact ? 84 : 110,
                                height: compact ? 122 : 156,
                                child: Cover(library, drama),
                              ),
                            ),
                            const SizedBox(width: 16),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    drama['title'],
                                    style: Theme.of(context)
                                        .textTheme
                                        .headlineSmall
                                        ?.copyWith(fontWeight: FontWeight.w800),
                                  ),
                                  if (tags.isNotEmpty) ...[
                                    const SizedBox(height: 8),
                                    Text(
                                      tags.join(' · '),
                                      style: TextStyle(
                                        color: Theme.of(context)
                                            .colorScheme
                                            .onSurfaceVariant,
                                      ),
                                    ),
                                  ],
                                  const SizedBox(height: 8),
                                  Wrap(
                                    children: [
                                      action(
                                        drama,
                                        'favorite',
                                        Icons.favorite_border,
                                        Icons.favorite,
                                        '收藏',
                                      ),
                                      action(
                                        drama,
                                        'follow',
                                        Icons.notifications_none,
                                        Icons.notifications_active,
                                        '追剧',
                                      ),
                                    ],
                                  ),
                                ],
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 18),
                        if (chapters.isNotEmpty)
                          FilledButton.icon(
                            icon: const Icon(Icons.play_arrow_rounded),
                            onPressed: () =>
                                play(drama, chapters, resume > 0 ? resume : 1),
                            label: Text(
                              resume > 0
                                  ? '续播第 $resume 集 · ${clock(number(progress?['positionMs']))}'
                                  : '播放第 1 集',
                            ),
                          ),
                        if (chapters.isNotEmpty &&
                            library.source(drama['source'] ?? '')?['offline'] ==
                                true)
                          TextButton.icon(
                            icon: const Icon(Icons.download_outlined),
                            label: const Text('离线下载'),
                            onPressed: () => queueDownloads(
                              context,
                              library,
                              drama,
                              chapters,
                            ),
                          ),
                        if (progress != null && resume == 0)
                          const Notice('上次观看的分集已不在列表中，请重新选集'),
                        if ((data['warning'] ?? '') != '')
                          Notice(data['warning']),
                        SectionHeading('选集 · ${chapters.length} 集'),
                        if (chapters.isEmpty)
                          Notice(
                            '暂无可选分集',
                            retry: () => setState(() => detail = load()),
                          ),
                      ],
                    ),
                  ),
                  SliverList.builder(
                    itemCount: chapters.length,
                    itemBuilder: (context, i) {
                      final chapter = chapters[i];
                      final p = library.value('progress', chapter['id']);
                      return Padding(
                        padding: const EdgeInsets.fromLTRB(16, 0, 16, 6),
                        child: Material(
                          color: Theme.of(context)
                              .colorScheme
                              .surfaceContainerLow,
                          borderRadius: BorderRadius.circular(8),
                          clipBehavior: Clip.antiAlias,
                          child: ListTile(
                            selected: i + 1 == resume,
                            leading: Text('${i + 1}'.padLeft(2, '0')),
                            title: Text(
                              (chapter['title'] ?? '') == ''
                                  ? '第 ${i + 1} 集'
                                  : chapter['title'],
                            ),
                            subtitle: p == null
                                ? null
                                : Text('已看 ${clock(number(p['positionMs']))}'),
                            trailing: const Icon(Icons.play_circle_outline),
                            onTap: () => play(drama, chapters, i + 1),
                          ),
                        ),
                      );
                    },
                  ),
                  if ((drama['description'] ?? '') != '')
                    SliverPadding(
                      padding: const EdgeInsets.fromLTRB(18, 12, 18, 24),
                      sliver: SliverToBoxAdapter(
                        child: Text(
                          drama['description'],
                          style: TextStyle(
                            height: 1.65,
                            color: Theme.of(context)
                                .colorScheme
                                .onSurfaceVariant,
                          ),
                        ),
                      ),
                    ),
                ],
              );
            },
          );
        },
      ),
    ),
  );
}
