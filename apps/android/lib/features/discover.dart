import 'dart:async';

import 'package:flutter/material.dart';

import '../core/core.dart';
import '../core/source_session.dart';
import 'brand.dart';
import 'detail.dart';
import 'library.dart';
import 'source_session_ui.dart';

class Discover extends StatelessWidget {
  const Discover(this.library, {super.key});
  final Library library;
  Future<void> choose(BuildContext context) async {
    final id = await showModalBottomSheet<String>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      builder: (context) => ListView(
        shrinkWrap: true,
        children: [
          const ListTile(title: Text('切换站源')),
          for (final s in library.sources)
            ListTile(
              enabled: s['available'] != false,
              selected: library.selected?['id'] == s['id'],
              title: Text(s['name']),
              subtitle: Text(
                s['available'] == false ? '暂不可用' : s['description'] ?? '',
              ),
              trailing: library.selected?['id'] == s['id']
                  ? const Icon(Icons.check)
                  : null,
              onTap: () => Navigator.pop(context, s['id']),
            ),
        ],
      ),
    );
    if (id == null || !context.mounted) return;
    try {
      await library.preference('source', id);
    } catch (e) {
      if (context.mounted) feedbackMessage(context, e);
    }
  }

  @override
  Widget build(BuildContext context) {
    final source = library.selected;
    return Scaffold(
      appBar: AppBar(
        title: const Brand(),
        actions: [
          VisualPrivacyToggle(library),
          TextButton.icon(
            onPressed: () => choose(context),
            style: TextButton.styleFrom(
              minimumSize: const Size(48, 44),
              backgroundColor: Theme.of(context).colorScheme.surfaceContainer,
              foregroundColor: Theme.of(context).colorScheme.onSurface,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(8),
              ),
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
            ),
            icon: const Icon(Icons.expand_more),
            iconAlignment: IconAlignment.end,
            label: ConstrainedBox(
              constraints: BoxConstraints(
                maxWidth: MediaQuery.sizeOf(context).width * .3,
              ),
              child: Text(
                source?['name'] ?? '选择站源',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
              ),
            ),
          ),
          const SizedBox(width: 12),
        ],
      ),
      body: source == null
          ? const Center(child: Notice('暂无可用站源，请联系本机管理员'))
          : _Catalog(library, source, key: ValueKey(source['id'])),
    );
  }
}

class _ShortFilm extends StatefulWidget {
  const _ShortFilm(this.library);
  final Library library;
  @override
  State<_ShortFilm> createState() => _ShortFilmState();
}

class _ShortFilmState extends State<_ShortFilm> {
  late final film = widget.library.bridge.call('catalog', {
    'source': 'playlet',
    'page': 1,
    'readId': 'studio',
  });
  @override
  Widget build(BuildContext context) => FutureBuilder(
    future: film,
    builder: (context, snapshot) {
      if (snapshot.hasError) return Notice(snapshot.error!);
      if (!snapshot.hasData || items(snapshot.data).isEmpty) {
        return const SizedBox.shrink();
      }
      final drama = items(snapshot.data).first;
      return Padding(
        padding: const EdgeInsets.only(bottom: 22),
        child: Material(
          borderRadius: BorderRadius.circular(12),
          clipBehavior: Clip.antiAlias,
          child: InkWell(
            onTap: () => showDetail(context, widget.library, drama),
            child: Ink(
              decoration: const BoxDecoration(
                image: DecorationImage(
                  image: AssetImage('assets/cloud.jpg'),
                  fit: BoxFit.cover,
                  alignment: Alignment.centerRight,
                ),
              ),
              child: Ink(
                decoration: const BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.centerLeft,
                    end: Alignment.centerRight,
                    colors: [Color(0xf018151b), Color(0x3518151b)],
                  ),
                ),
                padding: const EdgeInsets.fromLTRB(18, 20, 14, 20),
                child: ConstrainedBox(
                  constraints: const BoxConstraints(minHeight: 114),
                  child: Row(
                    children: [
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          mainAxisAlignment: MainAxisAlignment.center,
                          children: [
                            const Text(
                              'Playlet 放映室',
                              style: TextStyle(
                                fontWeight: FontWeight.w600,
                                color: Color(0xfff5d4ae),
                                fontSize: 12,
                              ),
                            ),
                            const SizedBox(height: 8),
                            Text(
                              drama['title'],
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontSize: 25,
                                fontWeight: FontWeight.w800,
                                color: Colors.white,
                              ),
                            ),
                            Text(
                              '原创无声短片 · ${drama['episodes']} 集',
                              style: const TextStyle(color: Color(0xfff7e9da)),
                            ),
                          ],
                        ),
                      ),
                      const SizedBox(width: 10),
                      const CircleAvatar(
                        radius: 20,
                        backgroundColor: accent,
                        foregroundColor: playletInk,
                        child: Icon(Icons.play_arrow_rounded, size: 26),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      );
    },
  );
}

class _Catalog extends StatefulWidget {
  const _Catalog(this.library, this.source, {super.key});
  final Library library;
  final Json source;
  @override
  State<_Catalog> createState() => _CatalogState();
}

class _CatalogState extends State<_Catalog> {
  static int serial = 0;
  Library get library => widget.library;
  String get source => widget.source['id'];
  final search = TextEditingController();
  final scroll = ScrollController();
  List<Json> categories = [], boards = [], results = [];
  String query = '', category = '', board = '', warning = '';
  int page = 0, totalPages = 0;
  String? readId;
  bool busy = false, more = false, checkingExtent = false;
  int emptyPages = 0;
  Object? error;
  Future<void> Function()? retry;

  @override
  void initState() {
    super.initState();
    scroll.addListener(checkAfterLayout);
    filters('categories');
    filters('rankingBoards');
    fetch();
  }

  Future<void> filters(String action) async {
    try {
      final list = items(await library.bridge.call(action, {'source': source}));
      if (!mounted) return;
      setState(() {
        if (action == 'categories') {
          categories = list.where((c) => c['id'] != '').toList();
        } else {
          boards = list.where((b) => b['source'] == source).toList();
        }
      });
    } catch (e) {
      if (mounted) {
        feedbackMessage(
          context,
          '${action == 'categories' ? '分类' : '榜单'}加载失败 · $e',
        );
      }
    }
  }

  void cancel() {
    final id = readId;
    if (id != null && busy) {
      unawaited(library.bridge.cancelRead(id).catchError((Object _) {}));
    }
  }

  @override
  void dispose() {
    cancel();
    search.dispose();
    scroll.dispose();
    super.dispose();
  }

  void checkAfterLayout() {
    if (!mounted || checkingExtent || busy || !more || error != null) return;
    checkingExtent = true;
    final binding = WidgetsBinding.instance;
    binding.addPostFrameCallback((_) {
      checkingExtent = false;
      loadNearBottom();
    });
    binding.ensureVisualUpdate();
  }

  void loadNearBottom() {
    if (!mounted || busy || !more || error != null || !scroll.hasClients) {
      return;
    }
    final position = scroll.position;
    if (position.hasContentDimensions && position.extentAfter <= 200) {
      unawaited(fetch(next: true));
    }
  }

  Future<void> fetch({bool next = false, bool force = false}) async {
    if (next && (busy || !more)) return;
    cancel();
    final id = readId = 'browse${++serial}';
    final requestedPage = next ? page + 1 : 1;
    setState(() {
      busy = true;
      error = null;
      retry = null;
      if (!next && !force) {
        results = [];
        page = totalPages = 0;
        more = false;
        emptyPages = 0;
        warning = '';
      }
    });
    if (!next && !force && scroll.hasClients) scroll.jumpTo(0);
    Object? dramaId(Json row) =>
        board.isEmpty ? row['id'] : row['drama']?['id'];
    final seen = <Object?>{if (next) ...results.map(dramaId)};
    try {
      final data = await library.bridge.call(
        board.isEmpty ? 'catalog' : 'rankings',
        {
          'source': source,
          'page': requestedPage,
          'force': force,
          'readId': id,
          if (board.isEmpty) ...{
            'query': query,
            'category': query.isEmpty ? category : '',
          } else
            'board': board,
        },
      );
      if (!mounted || readId != id) return;
      final unique = items(data).where((row) {
        final key = dramaId(row);
        return key != null && seen.add(key);
      }).toList();
      final lastPage = number(data['totalPages']);
      final hasMore = data['hasMore'] == true;
      if (!next) {
        results = [];
        emptyPages = 0;
      }
      results.addAll(unique);
      emptyPages = unique.isEmpty ? emptyPages + 1 : 0;
      page = requestedPage;
      totalPages = lastPage;
      more = hasMore && emptyPages < 2;
      warning = data['warning'] ?? '';
    } catch (e) {
      if (mounted && readId == id) {
        error = e;
        retry = () => fetch(next: next, force: true);
      }
    } finally {
      if (mounted && readId == id) {
        setState(() => busy = false);
        checkAfterLayout();
      }
    }
  }

  void select({String text = '', String group = '', String chart = ''}) {
    query = text.trim();
    category = group;
    board = chart;
    search.text = query;
    FocusScope.of(context).unfocus();
    fetch();
  }

  @override
  Widget build(BuildContext context) {
    final recent = library.recent.firstOrNull;
    final featured = query.isEmpty && category.isEmpty && board.isEmpty;
    final boardName = boards
        .where((item) => item['id'] == board)
        .firstOrNull?['name'];
    final categoryName = categories
        .where((item) => item['id'] == category)
        .firstOrNull?['name'];
    final title = switch ((query.isNotEmpty, boardName, categoryName)) {
      (true, _, _) => '搜索结果',
      (_, final String name, _) => name,
      (_, _, final String name) => name,
      _ => '为你推荐',
    };
    return RefreshIndicator(
      onRefresh: () => fetch(force: true),
      child: NotificationListener<ScrollMetricsNotification>(
        onNotification: (_) {
          checkAfterLayout();
          return false;
        },
        child: CustomScrollView(
          controller: scroll,
          keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
          physics: const AlwaysScrollableScrollPhysics(),
          slivers: [
            SliverPadding(
              padding: const EdgeInsets.fromLTRB(16, 6, 16, 0),
              sliver: SliverList.list(
                children: [
                  if (widget.source['search'] != false)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 14),
                      child: TextField(
                        controller: search,
                        textInputAction: TextInputAction.search,
                        onSubmitted: (v) => select(text: v),
                        decoration: InputDecoration(
                          hintText: '搜索${widget.source['name']}的剧集',
                          prefixIcon: IconButton(
                            tooltip: '搜索',
                            icon: const Icon(Icons.search),
                            onPressed: () => select(text: search.text),
                          ),
                          suffixIcon: ValueListenableBuilder(
                            valueListenable: search,
                            builder: (_, value, _) =>
                                value.text.isEmpty && query.isEmpty
                                ? const SizedBox.shrink()
                                : IconButton(
                                    tooltip: '清空搜索',
                                    icon: const Icon(Icons.close),
                                    onPressed: () => select(),
                                  ),
                          ),
                        ),
                      ),
                    ),
                  if (featured && recent != null)
                    Card(
                      margin: const EdgeInsets.only(bottom: 12),
                      child: ListTile(
                        leading: const Icon(Icons.play_circle_outline_rounded),
                        title: Text(
                          '继续观看 · ${recent['drama']['title']}',
                          overflow: TextOverflow.ellipsis,
                          maxLines: 2,
                        ),
                        subtitle: Text(
                          '第 ${recent['index']} 集 · ${clock(number(recent['positionMs']))}',
                        ),
                        trailing: const Icon(Icons.chevron_right_rounded),
                        onTap: () =>
                            showDetail(context, library, recent['drama']),
                      ),
                    ),
                  if (featured &&
                      source != 'playlet' &&
                      library.source('playlet') != null)
                    _ShortFilm(library),
                  Row(
                    children: [
                      Expanded(
                        child: Semantics(
                          header: true,
                          child: Text(
                            title,
                            style: Theme.of(context).textTheme.titleLarge
                                ?.copyWith(fontWeight: FontWeight.w800),
                          ),
                        ),
                      ),
                      if (boards.isNotEmpty)
                        PopupMenuButton<String>(
                          tooltip: '选择榜单',
                          onSelected: (v) => select(chart: v),
                          itemBuilder: (_) => [
                            for (final b in boards)
                              PopupMenuItem(
                                value: b['id'],
                                child: Text(b['name']),
                              ),
                          ],
                          child: const Padding(
                            padding: EdgeInsets.all(12),
                            child: Row(
                              children: [
                                Icon(
                                  Icons.local_fire_department_rounded,
                                  color: accent,
                                ),
                                Text('榜单'),
                              ],
                            ),
                          ),
                        ),
                    ],
                  ),
                  if (categories.isNotEmpty || !featured)
                    SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: Row(
                        spacing: 8,
                        children: [
                          ChoiceChip(
                            label: const Text('全部'),
                            selected: featured,
                            onSelected: (_) => select(),
                          ),
                          for (final c in categories)
                            ChoiceChip(
                              label: Text(c['name']),
                              selected: category == c['id'],
                              onSelected: (_) => select(group: c['id']),
                            ),
                        ],
                      ),
                    ),
                  if (warning.isNotEmpty) Notice(warning),
                  const SizedBox(height: 12),
                ],
              ),
            ),
            SliverPadding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              sliver: SliverGrid.builder(
                gridDelegate: SliverGridDelegateWithMaxCrossAxisExtent(
                  maxCrossAxisExtent: 184,
                  crossAxisSpacing: 12,
                  mainAxisSpacing: 16,
                  childAspectRatio:
                      MediaQuery.textScalerOf(context).scale(14) > 20
                      ? .49
                      : .57,
                ),
                itemCount: results.length,
                itemBuilder: (context, i) {
                  final row = results[i];
                  final Json drama = board.isEmpty ? row : row['drama'];
                  final badge = board.isEmpty
                      ? drama['badge'] ?? drama['score'] ?? ''
                      : 'TOP ${row['rank']}';
                  return InkWell(
                    onTap: () => showDetail(context, library, drama),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Expanded(
                          child: ClipRRect(
                            borderRadius: BorderRadius.circular(14),
                            child: Stack(
                              fit: StackFit.expand,
                              children: [
                                Cover(library, drama),
                                if (badge != '')
                                  Positioned(
                                    top: 0,
                                    left: 0,
                                    right: 0,
                                    child: Align(
                                      alignment: Alignment.topLeft,
                                      child: Container(
                                        decoration: const BoxDecoration(
                                          color: Color(0xd9211917),
                                          borderRadius: BorderRadius.only(
                                            bottomRight: Radius.circular(12),
                                          ),
                                        ),
                                        padding: const EdgeInsets.symmetric(
                                          vertical: 4,
                                          horizontal: 8,
                                        ),
                                        child: Text(
                                          '$badge',
                                          maxLines: 1,
                                          overflow: TextOverflow.ellipsis,
                                          style: const TextStyle(
                                            color: Colors.white,
                                            fontSize: 12,
                                            fontWeight: FontWeight.bold,
                                          ),
                                        ),
                                      ),
                                    ),
                                  ),
                              ],
                            ),
                          ),
                        ),
                        const SizedBox(height: 6),
                        Text(
                          drama['title'],
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(fontWeight: FontWeight.w700),
                        ),
                        Text(
                          (row['metric'] ?? '') != ''
                              ? row['metric']
                              : number(drama['episodes']) > 0
                              ? '${drama['episodes']} 集'
                              : library.sourceName(drama),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ],
                    ),
                  );
                },
              ),
            ),
            SliverToBoxAdapter(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Center(
                  child: busy
                      ? const CircularProgressIndicator()
                      : error != null
                      ? Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Notice(error!, retry: retry),
                            if (SourceSessionVerifier.isChallenge(error!) &&
                                SourceSessionVerifier.needsVerification(source))
                              Padding(
                                padding: const EdgeInsets.only(top: 8),
                                child: OutlinedButton.icon(
                                  onPressed: () async {
                                    final ok =
                                        await showSourceVerificationDialog(
                                          context,
                                          library.bridge,
                                          source,
                                        );
                                    if (ok && mounted) retry?.call();
                                  },
                                  icon: const Icon(
                                    Icons.verified_user_outlined,
                                  ),
                                  label: const Text('验证 SupJav 官网'),
                                ),
                              ),
                          ],
                        )
                      : results.isEmpty && warning.isEmpty
                      ? const Notice('没有找到剧集，试试其他关键词或站源')
                      : const SizedBox.shrink(),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
