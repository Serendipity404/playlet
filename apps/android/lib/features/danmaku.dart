import 'package:flutter/material.dart';

import '../core/core.dart';
import 'library.dart';

class Danmaku extends StatefulWidget {
  const Danmaku({
    super.key,
    required this.bridge,
    required this.session,
    required this.position,
    required this.duration,
    required this.size,
    required this.opacity,
  });
  final Core bridge;
  final String session;
  final int position, duration;
  final double size, opacity;

  @override
  State<Danmaku> createState() => _DanmakuState();
}

class _DanmakuState extends State<Danmaku> {
  static const lifetime = 5500;
  final comments = <Json>[];
  int? next;
  int generation = 0;
  bool loading = false;
  bool failed = false;

  @override
  void initState() {
    super.initState();
    reset();
  }

  void reset() {
    generation++;
    comments.clear();
    next = (widget.position - lifetime).clamp(0, widget.duration);
    loading = failed = false;
    fetch();
  }

  @override
  void didUpdateWidget(Danmaku oldWidget) {
    super.didUpdateWidget(oldWidget);
    final delta = widget.position - oldWidget.position;
    if (oldWidget.session != widget.session || delta < 0 || delta > lifetime) {
      reset();
    } else {
      comments.removeWhere(
        (c) => widget.position - number(c['timeMs']) >= lifetime,
      );
      fetch();
    }
  }

  Future<void> fetch() async {
    final start = next;
    if (loading ||
        start == null ||
        start > widget.position + 1500 ||
        start >= widget.duration) {
      return;
    }
    loading = true;
    final id = generation;
    try {
      final page = await widget.bridge.call('danmaku', {
        'playbackSession': widget.session,
        'startMs': start,
        'durationMs': widget.duration,
      });
      if (!mounted || generation != id) return;
      final cursor = number(page['nextMs']);
      next = cursor > start ? cursor : null;
      final seen = {
        for (final c in comments) c['id'] ?? '${c['timeMs']}:${c['text']}',
      };
      for (final item in items(page)) {
        if (item['timeMs'] == null ||
            (item['text'] ?? '') == '' ||
            number(item['timeMs']) < start) {
          continue;
        }
        if (seen.add(item['id'] ?? '${item['timeMs']}:${item['text']}')) {
          comments.add(item);
        }
      }
      comments.sort(
        (a, b) => number(a['timeMs']).compareTo(number(b['timeMs'])),
      );
    } catch (_) {
      if (!mounted || generation != id) return;
      failed = true;
      next = null;
    }
    setState(() => loading = false);
  }

  @override
  Widget build(BuildContext context) {
    if (failed && comments.isEmpty) {
      return const IgnorePointer(
        child: SafeArea(
          child: Align(
            alignment: Alignment(0, -.55),
            child: Text('弹幕暂不可用', style: TextStyle(color: Colors.white70)),
          ),
        ),
      );
    }
    return IgnorePointer(
      child: SafeArea(
        minimum: const EdgeInsets.only(top: 54, bottom: 112),
        child: LayoutBuilder(
          builder: (context, box) {
            final height = widget.size * 1.5;
            final rows = (box.maxHeight / height).floor().clamp(1, 5);
            final children = <Widget>[];
            for (final c in comments) {
              final age = widget.position - number(c['timeMs']);
              if (age < 0 || children.length >= rows) break;
              if (age >= lifetime) continue;
              final fraction = age / lifetime;
              children.add(
                Positioned(
                  top: height * children.length,
                  left: box.maxWidth * (1 - fraction),
                  child: FractionalTranslation(
                    translation: Offset(-fraction, 0),
                    child: ConstrainedBox(
                      constraints: BoxConstraints(maxWidth: box.maxWidth * 1.5),
                      child: Text(
                        '${c['text']}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: widget.size,
                          fontWeight: FontWeight.w700,
                          color: Colors.white,
                          shadows: const [
                            Shadow(
                              blurRadius: 4,
                              color: Colors.black,
                              offset: Offset(1, 1),
                            ),
                            Shadow(blurRadius: 2, color: Colors.black),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              );
            }
            return Opacity(
              opacity: widget.opacity,
              child: Stack(clipBehavior: Clip.hardEdge, children: children),
            );
          },
        ),
      ),
    );
  }
}
