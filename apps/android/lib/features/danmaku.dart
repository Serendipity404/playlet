import 'package:flutter/material.dart';
import 'package:video_player/video_player.dart';

import '../core/core.dart';
import 'library.dart';

class _Comment {
  const _Comment(this.time, this.text);

  final int time;
  final String text;
}

class DanmakuLoader {
  DanmakuLoader(this._bridge);

  final Core _bridge;
  String? _session;
  Future<List<_Comment>>? _comments;

  Future<List<_Comment>> _load(
    String session,
    int duration, {
    bool retry = false,
  }) {
    if (_session != session || retry) {
      _session = session;
      _comments = null;
    }
    return _comments ??= _read(session, duration);
  }

  Future<List<_Comment>> _read(String session, int duration) async {
    final page = await _bridge.call('danmaku', {
      'playbackSession': session,
      'durationMs': duration,
    });
    final comments = <_Comment>[];
    final seen = <Object>{};
    for (final item in items(page)) {
      final time = item['timeMs'];
      final text = item['text'];
      if (time is! num ||
          !time.isFinite ||
          time < 0 ||
          text is! String ||
          text.trim().isEmpty) {
        continue;
      }
      if (seen.add(item['id'] ?? (time, text))) {
        comments.add(_Comment(time.round(), text));
      }
    }
    return comments..sort((a, b) => a.time.compareTo(b.time));
  }
}

/// Interpolates the platform's position samples using a monotonic wall clock.
/// Small sample errors change the rate briefly so position remains continuous.
class DanmakuClock {
  double _sample = 0, _anchor = 0, _sampleTime = 0, _speed = 0, _rate = 0;
  static const _correctionMs = 600.0;
  static const _staleMs = 1500.0;

  double position(double now) =>
      _anchor + (now - _sampleTime).clamp(0, _staleMs) * _rate;

  void update(double sample, double now, double speed, {bool reset = false}) {
    if (!reset && sample == _sample && speed == _speed) return;
    final estimate = position(now);
    final delta = sample - estimate;
    final discontinuity = delta.abs() > _staleMs * speed.clamp(.5, 4);
    _anchor = reset || speed == 0 || speed != _speed || discontinuity
        ? sample
        : estimate;
    _rate = (speed + (sample - _anchor) / _correctionMs).clamp(
      speed * .8,
      speed * 1.2,
    );
    _sampleTime = now;
    _sample = sample;
    _speed = speed;
  }
}

class Danmaku extends StatefulWidget {
  const Danmaku({
    super.key,
    required this.loader,
    required this.video,
    required this.session,
    required this.duration,
    required this.enabled,
    required this.scrubbing,
    required this.size,
    required this.opacity,
  });

  final DanmakuLoader loader;
  final VideoPlayerController video;
  final String session;
  final int duration;
  final bool enabled, scrubbing;
  final double size, opacity;

  @override
  State<Danmaku> createState() => _DanmakuState();
}

class _DanmakuState extends State<Danmaku>
    with SingleTickerProviderStateMixin, WidgetsBindingObserver {
  final _wall = Stopwatch()..start();
  final _clock = DanmakuClock();
  final _position = ValueNotifier<double>(0);
  late final _ticker = createTicker((_) => _frame());
  Future<List<_Comment>>? _comments;
  _DanmakuPainter? _painter;
  bool _foreground = true;

  double get _now => _wall.elapsedMicroseconds / 1000;
  bool get _visible => widget.enabled && widget.opacity > 0;

  @override
  void initState() {
    super.initState();
    final state = WidgetsBinding.instance.lifecycleState;
    _foreground = state == null || state == AppLifecycleState.resumed;
    WidgetsBinding.instance.addObserver(this);
    widget.video.addListener(_sync);
    if (_visible) _load();
    _sync(reset: true);
  }

  @override
  void didUpdateWidget(Danmaku oldWidget) {
    super.didUpdateWidget(oldWidget);
    final changedVideo = oldWidget.video != widget.video;
    if (changedVideo) {
      oldWidget.video.removeListener(_sync);
      widget.video.addListener(_sync);
    }
    if (oldWidget.session != widget.session ||
        oldWidget.loader != widget.loader) {
      _comments = null;
      _painter?.clear();
      _painter = null;
    }
    if (_visible && _comments == null) _load();
    _sync(reset: changedVideo || oldWidget.scrubbing != widget.scrubbing);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    _foreground = state == AppLifecycleState.resumed;
    _sync(reset: true);
  }

  void _load({bool retry = false}) {
    _comments = widget.loader._load(
      widget.session,
      widget.duration,
      retry: retry,
    );
  }

  void _sync({bool reset = false}) {
    final value = widget.video.value;
    final moving =
        _visible &&
        _foreground &&
        !widget.scrubbing &&
        value.isPlaying &&
        !value.isBuffering &&
        !value.isCompleted &&
        !value.hasError;
    _clock.update(
      value.position.inMicroseconds / 1000,
      _now,
      moving ? value.playbackSpeed : 0,
      reset: reset,
    );
    _frame();
    if (moving && !_ticker.isActive) _ticker.start();
    if (!moving && _ticker.isActive) _ticker.stop();
  }

  void _frame() {
    _position.value = _clock
        .position(_now)
        .clamp(0.0, widget.duration.toDouble());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    widget.video.removeListener(_sync);
    _ticker.dispose();
    _position.dispose();
    _painter?.clear();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (!_visible) return const SizedBox.shrink();
    return FutureBuilder<List<_Comment>>(
      future: _comments,
      builder: (context, snapshot) {
        if (snapshot.connectionState != ConnectionState.done) {
          return const SizedBox.shrink();
        }
        if (snapshot.hasError) {
          return SafeArea(
            child: Align(
              alignment: const Alignment(0, -.55),
              child: TextButton(
                onPressed: () => setState(() => _load(retry: true)),
                child: const Text('弹幕暂不可用 · 重试'),
              ),
            ),
          );
        }
        final comments = snapshot.requireData;
        if (comments.isEmpty) return const SizedBox.shrink();
        final scaler = MediaQuery.textScalerOf(context);
        final direction = Directionality.of(context);
        final reducedMotion = MediaQuery.disableAnimationsOf(context);
        final painter = _painter;
        if (painter == null ||
            painter.comments != comments ||
            painter.fontSize != widget.size ||
            painter.scaler != scaler ||
            painter.direction != direction ||
            painter.reducedMotion != reducedMotion) {
          painter?.clear();
          _painter = _DanmakuPainter(
            comments,
            _position,
            widget.size,
            scaler,
            direction,
            reducedMotion,
          );
        }
        return IgnorePointer(
          child: SafeArea(
            minimum: const EdgeInsets.only(top: 54, bottom: 112),
            child: Opacity(
              opacity: widget.opacity,
              child: RepaintBoundary(child: CustomPaint(painter: _painter)),
            ),
          ),
        );
      },
    );
  }
}

class _DanmakuPainter extends CustomPainter {
  _DanmakuPainter(
    this.comments,
    this.position,
    this.fontSize,
    this.scaler,
    this.direction,
    this.reducedMotion,
  ) : super(repaint: position);

  static const _lifetime = 5500;
  static const _textCacheLimit = 24;
  final List<_Comment> comments;
  final ValueNotifier<double> position;
  final double fontSize;
  final TextScaler scaler;
  final TextDirection direction;
  final bool reducedMotion;
  final _schedule = <({_Comment comment, int row})>[];
  final _text = <int, TextPainter>{};
  Size? _bounds;

  void clear() {
    for (final painter in _text.values) {
      painter.dispose();
    }
    _text.clear();
  }

  void _layout(Size box, double rowHeight) {
    clear();
    _schedule.clear();
    _bounds = box;
    final endTimes = List.filled(
      (box.height / rowHeight).floor().clamp(1, 5),
      0,
    );
    for (final comment in comments) {
      final row = endTimes.indexWhere((end) => end <= comment.time);
      if (row == -1) continue;
      _schedule.add((comment: comment, row: row));
      endTimes[row] = comment.time + _lifetime;
    }
  }

  int _after(double time) {
    var low = 0;
    var high = _schedule.length;
    while (low < high) {
      final middle = (low + high) ~/ 2;
      if (_schedule[middle].comment.time <= time) {
        low = middle + 1;
      } else {
        high = middle;
      }
    }
    return low;
  }

  @override
  void paint(Canvas canvas, Size box) {
    if (box.isEmpty) return;
    final rowHeight = scaler.scale(fontSize) * 1.5;
    if (box != _bounds) _layout(box, rowHeight);
    final now = position.value;
    final start = _after(now - _lifetime);
    final end = _after(now);
    if (start == end) return;
    canvas.save();
    canvas.clipRect(Offset.zero & box);
    for (var index = start; index < end; index++) {
      final entry = _schedule[index];
      final painter = _text.putIfAbsent(
        index,
        () => TextPainter(
          text: TextSpan(
            text: entry.comment.text,
            style: TextStyle(
              fontSize: fontSize,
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
          maxLines: 1,
          ellipsis: '…',
          textScaler: scaler,
          textDirection: direction,
        )..layout(maxWidth: box.width * .9),
      );
      if (_text.length > _textCacheLimit) {
        _text.remove(_text.keys.first)?.dispose();
      }
      final fraction = (now - entry.comment.time) / _lifetime;
      final x = reducedMotion
          ? (box.width - painter.width) / 2
          : box.width - fraction * (box.width + painter.width);
      painter.paint(canvas, Offset(x, rowHeight * entry.row));
    }
    canvas.restore();
  }

  @override
  bool shouldRepaint(_DanmakuPainter oldDelegate) => true;
}
