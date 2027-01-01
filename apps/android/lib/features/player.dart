import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';
import 'package:video_player/video_player.dart';

import '../core/core.dart';
import '../core/source_session.dart';
import 'brand.dart';
import 'cast.dart';
import 'danmaku.dart';
import 'library.dart';
import 'source_session_ui.dart';

const hongguoOrigin = 'https://hongguoduanju.com';

class Player extends StatefulWidget {
  const Player({
    super.key,
    required this.library,
    required this.drama,
    required this.chapters,
    required this.index,
    required this.positionMs,
    this.offline = false,
  });

  final Library library;
  final Json drama;
  final List<Json> chapters;
  final int index;
  final int positionMs;
  final bool offline;

  @override
  State<Player> createState() => _PlayerState();
}

class _PlayerState extends State<Player> with WidgetsBindingObserver {
  final _theme = cinema(false);
  late final _library = widget.library;
  late int _index = widget.chapters.isEmpty
      ? 1
      : widget.index.clamp(1, widget.chapters.length);
  late final _pages = PageController(initialPage: _index - 1);
  Json get _chapter => widget.chapters[_index - 1];
  // An offline route has just one page, but keeps the original episode number.
  int get _episodeIndex => widget.offline ? widget.index : _index;
  String get _episode => _chapter['title'] ?? '第 $_episodeIndex 集';
  late final int _preferredQuality = _defaultQuality();
  late int _quality = _preferredQuality;
  bool _autoPlay = true;
  Object? _preference(String key) =>
      _library.value('preference', key)?['value'];
  int _defaultQuality() {
    final value = _preference('quality');
    return value is num && value.isFinite && value >= 0 ? value.toInt() : 0;
  }

  late double _speed = _bounded('speed', 1, .25, 4);
  late double _volume =
      _library.defaultVolume(restricted: _source?['adult'] == true) / 100;
  late double _opacity = _bounded('danmakuOpacity', .9, 0, 1);
  late double _size = _bounded('danmakuSize', 18, 12, 36);
  late bool _comments = _preference('danmaku') != false;
  late final _danmaku = DanmakuLoader(_library.bridge);
  double _bounded(String key, double fallback, double min, double max) {
    final value = _preference(key);
    return value is num && value.isFinite
        ? value.toDouble().clamp(min, max)
        : fallback;
  }

  Json? get _source => _library.source(widget.drama['source'] ?? '');
  bool get _feedCapable =>
      !widget.offline && _source?['continuousFeed'] == true;
  bool _feedMode = false;
  bool _finished = false;
  Json? _preloaded;
  int _preloadedIndex = 0;
  int _preloadRequest = 0;
  int? _preloadPendingIndex;
  bool get _hasComments =>
      !widget.offline &&
      (_plan?['session'] ?? '') != '' &&
      _source?['danmaku'] != false &&
      ((_plan?['danmakuId'] ?? '') != '' || _source?['danmaku'] == true);
  Set<int> get _qualities {
    final options = _plan?['qualities'];
    if (widget.offline || options is! List) return {};
    return options.map(number).where((q) => q > 0).toSet();
  }

  VideoPlayerController? _video;
  Json? _plan;
  int _generation = 0;
  int _position = 0;
  int _duration = 0;
  int? _scrub;
  String _failure = '';
  bool get _failed => _failure.isNotEmpty;
  bool _challenge = false;
  bool _switching = false;
  bool _visible = true;
  bool _locked = false;
  bool _panelOpen = false;
  final _unlockFocus = FocusNode();
  bool _fullscreen = false;
  bool _closed = false;
  bool _pendingPlay = false;
  Timer? _hide, _periodic, _watchdog;
  Future<void> _saves = Future.value();

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _feedMode = _feedCapable;
    if (_feedMode) _applySystemUi();
    if (widget.chapters.isNotEmpty) {
      _position = widget.positionMs < 0 ? 0 : widget.positionMs;
      _load();
      _periodic = Timer.periodic(const Duration(seconds: 5), (_) {
        if (_video?.value.isPlaying == true) _save();
      });
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused) _save();
    if (state == AppLifecycleState.resumed && _pendingPlay) {
      _pendingPlay = false;
      _toggle();
    }
  }

  Future<int> _readPosition(VideoPlayerController? video, int cached) async {
    if (video != null &&
        video.value.isInitialized &&
        !video.value.isCompleted) {
      try {
        return (await video.position)?.inMilliseconds ?? cached;
      } catch (_) {
        // The platform player may already have been removed during navigation.
      }
    }
    return cached;
  }

  void _save() {
    if (_duration <= 0) return;
    final key = _chapter['id'];
    if (key is! String || key.isEmpty) return;
    final drama = widget.drama;
    final index = _episodeIndex;
    final duration = _duration;
    final snapshot = _readPosition(_video, _position);
    _saves = _saves
        .then((_) async {
          final ms = (await snapshot).clamp(0, duration);
          await _library.change('progress', key, {
            'drama': drama,
            'chapterId': key,
            'index': index,
            'positionMs': ms,
            'durationMs': duration,
          });
        })
        .catchError((Object error) {
          if (mounted && !_closed) feedbackMessage(context, '进度保存失败');
        });
  }

  Future<void> _release(Json? plan) async {
    final token = plan?['session'];
    if (token is! String || token.isEmpty) return;
    try {
      await _library.bridge.call('release', {'playbackSession': token});
    } on CoreError {
      // Expired sessions have already been released by the core.
    }
  }

  void _detach() {
    _generation++;
    _watchdog?.cancel();
    _watchdog = null;
    _hide?.cancel();
    _pendingPlay = false;
    _scrub = null;
    _video?.removeListener(_changed);
    _video?.dispose();
    _video = null;
    _plan = null;
    _duration = 0;
    _visible = !_feedMode;
  }

  void _dropPreload() {
    _preloadRequest++;
    _preloadPendingIndex = null;
    final plan = _preloaded;
    _preloaded = null;
    _preloadedIndex = 0;
    if (plan != null) _release(plan);
  }

  void _select(int index, {bool retry = false}) {
    if (_closed || index < 1 || index > widget.chapters.length) return;
    if (_preloadedIndex != index) _dropPreload();
    _save();
    _release(_plan);
    _detach();
    setState(() {
      _index = index;
      if (!retry) {
        _position = 0;
        _autoPlay = true;
        _quality = _preferredQuality;
      }
      _failure = '';
      _switching = false;
      _finished = false;
      _challenge = false;
    });
    _load(force: retry);
  }

  Future<Json> _fallback(Json previous) async {
    try {
      return await _library.bridge.call('fallback', {
        'playbackSession': previous['session'],
      });
    } catch (_) {
      _release(previous);
      rethrow;
    }
  }

  Future<void> _load({bool force = false, Json? previous}) async {
    final id = _generation;
    try {
      Json? reused;
      if (previous == null &&
          !force &&
          _preloaded != null &&
          _preloadedIndex == _index) {
        reused = _preloaded;
        _preloaded = null;
        _preloadedIndex = 0;
      } else if (previous == null && _preloaded != null) {
        _dropPreload();
      }
      final Json plan =
          reused ??
          (previous == null
              ? await _library.bridge.call(
                  widget.offline ? 'localPlayback' : 'resolve',
                  {
                    'drama': widget.drama,
                    'chapter': _chapter,
                    'index': _episodeIndex,
                    if (!widget.offline) ...{
                      'quality': _quality,
                      'force': force,
                    },
                  },
                )
              : await _fallback(previous));
      if (id != _generation) {
        _release(plan);
        return;
      }
      _plan = plan;
      final decrypted = plan['decryptedUrl'];
      final rawUrl = decrypted is String && decrypted.isNotEmpty
          ? decrypted
          : plan['url'];
      final url = Uri.parse(rawUrl as String);
      if (url.scheme != 'http' ||
          url.host != '127.0.0.1' ||
          url.userInfo.isNotEmpty) {
        _fail(id, '播放地址无效，请重新加载');
        return;
      }
      final hls =
          plan['format'] == 'hls' ||
          (plan['format'] == null && url.path.toLowerCase().endsWith('.m3u8'));
      final video = VideoPlayerController.networkUrl(
        url,
        formatHint: hls ? VideoFormat.hls : null,
      );
      _video = video;
      await video.initialize().timeout(const Duration(seconds: 25));
      if (id != _generation) return;
      final duration = video.value.duration.inMilliseconds;
      if (_position >= duration) _position = 0;
      if (_position > 0) await video.seekTo(Duration(milliseconds: _position));
      if (id != _generation) return;
      if (_speed != 1) await video.setPlaybackSpeed(_speed);
      if (id != _generation) return;
      await video.setVolume(_volume);
      if (id != _generation) return;
      video.addListener(_changed);
      setState(() {
        _duration = duration;
        _switching = false;
        _finished = false;
      });
      if (!_autoPlay) {
        if (id == _generation && _feedMode) {
          _preloadNext(id);
          setState(() => _visible = true);
        }
        return;
      }
      if (WidgetsBinding.instance.lifecycleState == AppLifecycleState.paused) {
        _pendingPlay = true;
      } else {
        await video.play();
        if (id == _generation) {
          if (_feedMode) {
            _preloadNext(id);
            _hide?.cancel();
            if (!_finished && !video.value.isCompleted) {
              setState(() => _visible = false);
            }
          } else {
            _reveal();
          }
        }
      }
    } on CoreError catch (error) {
      _challenge = SourceSessionVerifier.isChallenge(error);
      _fail(id, error.message);
    } on TimeoutException {
      _fail(id, '媒体连接超时，请检查网络后重试');
    } on PlatformException catch (error) {
      _fail(id, _mediaFailure(error.message));
    } on FormatException {
      _fail(id, '播放地址无效，请重新加载');
    } catch (_) {
      _fail(id);
    }
  }

  String? _mediaFailure(String? description) {
    final detail = description?.toLowerCase() ?? '';
    if (RegExp(
      r'decod|codec|extractor|renderer|unrecognized|format unsupported',
    ).hasMatch(detail)) {
      return '此设备无法解码当前线路，请尝试其他清晰度或站源';
    }
    if (RegExp(r'http|network|timed? ?out|connect|socket|fetch')
        .hasMatch(detail)) {
      return '无法连接媒体，请检查网络或站源代理后重试';
    }
    return null;
  }

  void _preloadNext(int id) {
    if (!_feedMode || widget.offline || _index >= widget.chapters.length) {
      return;
    }
    final next = _index + 1;
    if (_preloadedIndex == next || _preloadPendingIndex == next) return;
    _dropPreload();
    final request = _preloadRequest;
    _preloadPendingIndex = next;
    _library.bridge
        .call('resolve', {
          'drama': widget.drama,
          'chapter': widget.chapters[next - 1],
          'index': next,
          'quality': _preferredQuality,
          'force': false,
        })
        .then<void>((value) {
          final plan = value is Json ? value : null;
          if (plan == null ||
              !mounted ||
              _closed ||
              id != _generation ||
              request != _preloadRequest ||
              !_feedMode ||
              _preloaded != null ||
              _index + 1 != next) {
            if (plan != null) _release(plan);
            return;
          }
          _preloaded = plan;
          _preloadedIndex = next;
        })
        .catchError((Object _) {})
        .whenComplete(() {
          if (request == _preloadRequest) _preloadPendingIndex = null;
        });
  }

  void _fail(int id, [String? reason]) {
    if (id != _generation) return;
    final previous = _plan;
    _save();
    _detach();
    final fallback =
        !widget.offline &&
        previous != null &&
        number(previous['routeIndex']) + 1 < number(previous['routeCount']);
    setState(() {
      _switching = fallback;
      _failure = fallback
          ? ''
          : reason ??
                (widget.offline
                    ? '无法读取离线文件，请检查下载是否完整'
                    : previous == null
                    ? '该分集暂无可用线路，请重新加载或切换站源'
                    : '当前线路暂时无法播放，请重试或切换站源');
    });
    if (fallback) {
      _load(previous: previous);
    } else {
      _release(previous);
    }
  }

  void _changed() {
    final value = _video!.value;
    final id = _generation;
    if (value.hasError) return _fail(id, _mediaFailure(value.errorDescription));
    if (value.isBuffering && value.isPlaying) {
      _watchdog ??= Timer(
        const Duration(seconds: 25),
        () => _fail(id, '媒体连接超时，请检查网络后重试'),
      );
    } else {
      _watchdog?.cancel();
      _watchdog = null;
    }
    _position = value.isCompleted ? _duration : value.position.inMilliseconds;
    if (value.isCompleted) {
      if (_index < widget.chapters.length) {
        _pages.jumpToPage(_index);
        return;
      }
      _save();
      if (_feedMode) {
        _finished = true;
        _hide?.cancel();
        _visible = true;
      }
    }
    if (!value.isPlaying) _visible = true;
    setState(() {});
  }

  void _reveal() {
    _hide?.cancel();
    setState(() => _visible = true);
    _hide = Timer(const Duration(seconds: 3), () {
      if (_video?.value.isPlaying == true && _scrub == null && !_panelOpen) {
        setState(() => _visible = false);
      }
    });
  }

  void _lock(bool locked) {
    _hide?.cancel();
    setState(() {
      _locked = locked;
      _visible = !locked;
    });
    if (locked) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _locked) _unlockFocus.requestFocus();
      });
    } else {
      _reveal();
    }
  }

  Future<void> _showOptions() async {
    _hide?.cancel();
    _panelOpen = true;
    await showModalBottomSheet<void>(
      context: context,
      useSafeArea: true,
      showDragHandle: true,
      builder: (context) => Padding(
        padding: const EdgeInsets.fromLTRB(16, 0, 16, 20),
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text('播放设置', style: Theme.of(context).textTheme.titleLarge),
              StatefulBuilder(
                builder: (context, update) => ListTile(
                  leading: const Icon(Icons.volume_up_outlined),
                  title: Text('本次播放音量 · ${(_volume * 100).round()}%'),
                  subtitle: Slider(
                    value: _volume,
                    divisions: 100,
                    semanticFormatterCallback: (value) =>
                        '本次播放音量 ${(value * 100).round()}%',
                    onChanged: (value) {
                      update(() => _volume = value);
                      _applyVolume();
                    },
                  ),
                ),
              ),
              if (_hasComments)
                ListTile(
                  leading: Icon(
                    _comments
                        ? Icons.subtitles_rounded
                        : Icons.subtitles_off_outlined,
                  ),
                  title: const Text('弹幕设置'),
                  onTap: () {
                    Navigator.pop(context);
                    _commentSettings(this.context);
                  },
                ),
              if (_canCast)
                ListTile(
                  leading: const Icon(Icons.cast_rounded),
                  title: const Text('投屏'),
                  onTap: () {
                    Navigator.pop(context);
                    _cast(this.context);
                  },
                ),
            ],
          ),
        ),
      ),
    );
    _panelOpen = false;
    if (mounted && !_closed) _reveal();
  }

  Future<void> _showEpisodes() async {
    _hide?.cancel();
    _panelOpen = true;
    final episode = await showModalBottomSheet<int>(
      context: context,
      useSafeArea: true,
      showDragHandle: true,
      builder: (context) => Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            '选集 · 共 ${widget.chapters.length} 集',
            style: Theme.of(context).textTheme.titleLarge,
          ),
          const SizedBox(height: 8),
          Flexible(
            child: ListView.builder(
              shrinkWrap: true,
              itemCount: widget.chapters.length,
              itemBuilder: (context, index) => ListTile(
                selected: index + 1 == _index,
                leading: Text('${index + 1}'),
                title: Text(
                  '${widget.chapters[index]['title'] ?? '第 ${index + 1} 集'}',
                ),
                onTap: () => Navigator.pop(context, index),
              ),
            ),
          ),
        ],
      ),
    );
    _panelOpen = false;
    if (!mounted || _closed) return;
    if (episode != null) _pages.jumpToPage(episode);
    _reveal();
  }

  void _tapVideo(bool ready) {
    if (ready && !_failed && (_visible || _video?.value.isPlaying != true)) {
      _toggle();
    } else {
      _reveal();
    }
  }

  Future<void> _toggle() async {
    final video = _video;
    if (video == null || !video.value.isInitialized) return;
    final id = _generation;
    _reveal();
    try {
      if (video.value.isPlaying) {
        _autoPlay = false;
        await video.pause();
        if (id == _generation) _save();
      } else {
        _autoPlay = true;
        _finished = false;
        await video.play();
      }
    } catch (_) {
      _fail(id);
    }
  }

  Future<void> _seek(double ms) async {
    final id = _generation;
    final video = _video;
    if (video == null || _duration <= 0) return;
    try {
      setState(() => _scrub = ms.round());
      await video.seekTo(Duration(milliseconds: ms.round()));
      if (id != _generation) return;
      _scrub = null;
      _reveal();
      _save();
    } catch (_) {
      _fail(id);
    }
  }

  Future<void> _store(String key, Object value) async {
    try {
      await _library.preference(key, value);
    } catch (_) {
      if (mounted && !_closed) feedbackMessage(context, '播放偏好保存失败');
    }
  }

  Future<void> _changeQuality(int quality) async {
    final id = _generation;
    if (_quality == quality || _video == null) return;
    final position = await _readPosition(_video, _position);
    if (id != _generation) return;
    _autoPlay = _video!.value.isPlaying;
    _position = position;
    _quality = quality;
    _select(_index, retry: true);
  }

  Future<void> _applyVolume() async {
    final video = _video;
    if (video?.value.isInitialized != true) return;
    try {
      await video!.setVolume(_volume);
    } catch (_) {
      if (mounted && !_closed && video == _video) {
        feedbackMessage(context, '当前视频的音量调整失败');
      }
    }
  }

  Future<void> _changeSpeed(double speed) async {
    final video = _video;
    if (video == null) return;
    try {
      await video.setPlaybackSpeed(speed);
      if (video != _video) return;
      setState(() => _speed = speed);
      _reveal();
      await _store('speed', speed);
    } catch (_) {
      if (mounted && !_closed) feedbackMessage(context, '当前视频不支持此倍速');
    }
  }

  Future<void> _cast(BuildContext context) async {
    final video = _video;
    if (video == null) return;
    final playing = video.value.isPlaying;
    if (playing) await _toggle();
    final start = await _readPosition(video, _position);
    if (video != _video || !context.mounted) return;
    int? remote;
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (_) => CastSheet(
        bridge: _library.bridge,
        media: {
          'drama': widget.drama,
          'chapter': _chapter,
          'index': _episodeIndex,
          'quality': _quality,
          'startMs': start,
        },
        duration: _duration,
        onPosition: (ms) => remote = ms,
      ),
    );
    if (video != _video) return;
    if (remote != null) await _seek(remote!.toDouble());
    if (playing && video == _video && !video.value.isPlaying) await _toggle();
  }

  Future<void> _commentSettings(BuildContext context) async {
    _hide?.cancel();
    await showModalBottomSheet<void>(
      context: context,
      showDragHandle: true,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (_) => StatefulBuilder(
        builder: (context, update) {
          void change(VoidCallback fn) {
            if (!mounted) return;
            setState(fn);
            update(() {});
          }

          Widget slider(
            String label,
            double value,
            double min,
            double max,
            int divisions,
            ValueChanged<double> onChange,
            String key,
          ) => Row(
            children: [
              Text(label),
              Expanded(
                child: Slider(
                  value: value,
                  min: min,
                  max: max,
                  divisions: divisions,
                  onChanged: _comments
                      ? (v) => change(() => onChange(v))
                      : null,
                  onChangeEnd: (v) => _store(key, v),
                ),
              ),
              Text(
                key == 'danmakuSize'
                    ? '${value.round()}'
                    : '${(value * 100).round()}%',
              ),
            ],
          );
          return SafeArea(
            child: SingleChildScrollView(
              padding: const EdgeInsets.fromLTRB(20, 0, 20, 24),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('显示弹幕'),
                    secondary: const Icon(Icons.subtitles_outlined),
                    value: _comments,
                    onChanged: (v) {
                      change(() => _comments = v);
                      _store('danmaku', v);
                    },
                  ),
                  slider(
                    '字号',
                    _size,
                    12,
                    36,
                    12,
                    (v) => _size = v,
                    'danmakuSize',
                  ),
                  slider(
                    '不透明度',
                    _opacity,
                    0,
                    1,
                    20,
                    (v) => _opacity = v,
                    'danmakuOpacity',
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
    if (mounted && !_closed) _reveal();
  }

  bool get _canCast =>
      !widget.offline && _source?['cast'] != false && _plan?['cast'] != false;

  Widget _shortcuts() {
    final qualities = _qualities;
    final route = number(_plan?['routeIndex']) + 1;
    final routeCount = number(_plan?['routeCount']);
    final actual = number(_plan?['quality']);
    final selected = _quality == 0
        ? 0
        : (qualities.contains(actual) ? actual : _quality);
    final label = _quality == 0
        ? (actual > 0 ? '自动 · ${actual}P' : '清晰度')
        : (actual > 0 ? '${actual}P' : '${_quality}P');
    return Align(
      alignment: Alignment.centerRight,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8),
        child: Wrap(
          alignment: WrapAlignment.end,
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: 6,
          children: [
            if (qualities.isNotEmpty)
              PopupMenuButton<int>(
                tooltip: '清晰度',
                initialValue: selected,
                onSelected: (quality) {
                  _reveal();
                  _changeQuality(quality);
                },
                onOpened: () => _hide?.cancel(),
                onCanceled: _reveal,
                itemBuilder: (_) => [
                  for (final q in [0, ...qualities])
                    CheckedPopupMenuItem(
                      value: q,
                      checked: q == selected,
                      child: Text(q == 0 ? '自动' : '${q}P'),
                    ),
                ],
                child: _shortcutLabel(label),
              ),
            if (routeCount > 1 && !widget.offline)
              TextButton(
                style: TextButton.styleFrom(minimumSize: const Size(48, 48)),
                onPressed: route < routeCount ? () => _fail(_generation) : null,
                child: Text('线路 $route/$routeCount'),
              ),
            PopupMenuButton<double>(
              tooltip: '播放倍速',
              initialValue: _speed,
              onSelected: (speed) {
                _reveal();
                _changeSpeed(speed);
              },
              onOpened: () => _hide?.cancel(),
              onCanceled: _reveal,
              itemBuilder: (_) => [
                for (final speed in const [
                  .5,
                  .75,
                  1.0,
                  1.25,
                  1.5,
                  1.75,
                  2.0,
                  2.5,
                  3.0,
                ])
                  CheckedPopupMenuItem(
                    value: speed,
                    checked: speed == _speed,
                    child: Text('$speed×'),
                  ),
              ],
              child: _shortcutLabel(_speed == 1 ? '1×' : '$_speed×'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _shortcutLabel(String label) => ConstrainedBox(
    constraints: const BoxConstraints(minWidth: 48, minHeight: 48),
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(label),
          const Icon(Icons.arrow_drop_down_rounded, size: 16),
        ],
      ),
    ),
  );

  void _applySystemUi() {
    SystemChrome.setPreferredOrientations(
      _feedMode
          ? [DeviceOrientation.portraitUp]
          : _fullscreen
          ? [DeviceOrientation.landscapeLeft, DeviceOrientation.landscapeRight]
          : [],
    );
    SystemChrome.setEnabledSystemUIMode(
      _feedMode || _fullscreen
          ? SystemUiMode.immersiveSticky
          : SystemUiMode.edgeToEdge,
    );
  }

  void _setFullscreen(bool full) {
    if (full && _feedMode) {
      _switchFeedMode(false);
    }
    setState(() => _fullscreen = full);
    _applySystemUi();
    _reveal();
  }

  void _switchFeedMode(bool feed) {
    if (!_feedCapable || _closed) return;
    if (feed) _fullscreen = false;
    if (!feed) _dropPreload();
    _hide?.cancel();
    setState(() {
      _feedMode = feed;
      _finished = false;
      _visible = !feed || _video?.value.isPlaying != true;
    });
    _applySystemUi();
    if (feed) {
      _preloadNext(_generation);
      if (_visible) _reveal();
    } else {
      _reveal();
    }
  }

  void _close() {
    if (_closed) return;
    _closed = true;
    WidgetsBinding.instance.removeObserver(this);
    _periodic?.cancel();
    _save();
    _release(_plan);
    _dropPreload();
    _detach();
    SystemChrome.setPreferredOrientations([]);
    SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
  }

  @override
  void dispose() {
    _close();
    _unlockFocus.dispose();
    _pages.dispose();
    super.dispose();
  }

  Uri? get _official {
    final page = _chapter['pageUrl'];
    if (page is! String) return null;
    if (widget.drama['source'] != 'hongguo' ||
        !page.startsWith(hongguoOrigin) ||
        !RegExp(r'^/player/[0-9]+/[A-Za-z0-9_-]+$')
            .hasMatch(page.substring(hongguoOrigin.length))) {
      return null;
    }
    return Uri.parse(page);
  }

  Future<void> _openOfficial(Uri url) async {
    try {
      if (await launchUrl(url, mode: LaunchMode.externalApplication)) return;
    } catch (_) {
      // A device without a browser may throw instead of returning false.
    }
    if (mounted && !_closed) feedbackMessage(context, '无法打开站源官网');
  }

  Widget _error() {
    final official = widget.offline ? null : _official;
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Icon(
              Icons.videocam_off_outlined,
              size: 38,
              color: Colors.white60,
            ),
            const SizedBox(height: 14),
            Semantics(
              liveRegion: true,
              child: Text(_failure, textAlign: TextAlign.center),
            ),
            const SizedBox(height: 16),
            Wrap(
              alignment: WrapAlignment.center,
              spacing: 12,
              runSpacing: 8,
              children: [
                OutlinedButton.icon(
                  onPressed: () => _select(_index, retry: true),
                  icon: const Icon(Icons.refresh),
                  label: const Text('重试'),
                ),
                if (_challenge &&
                    !widget.offline &&
                    SourceSessionVerifier.needsVerification(
                      '${widget.drama['source'] ?? ''}',
                    ))
                  OutlinedButton.icon(
                    onPressed: () async {
                      final sourceId = '${widget.drama['source'] ?? ''}';
                      final ok = await showSourceVerificationDialog(
                        context,
                        _library.bridge,
                        sourceId,
                      );
                      if (ok && mounted) _select(_index, retry: true);
                    },
                    icon: const Icon(Icons.verified_user_outlined),
                    label: const Text('验证 SupJav 官网'),
                  ),
                if (official != null)
                  FilledButton.icon(
                    onPressed: () => _openOfficial(official),
                    icon: const Icon(Icons.open_in_new),
                    label: const Text('前往红果观看'),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _controls(bool ready) {
    final playing = _video?.value.isPlaying == true;
    final count = widget.chapters.length;
    final shown = _scrub ?? _position;
    return IgnorePointer(
      ignoring: !_visible,
      child: AnimatedOpacity(
        opacity: _visible ? 1 : 0,
        duration: const Duration(milliseconds: 180),
        child: Stack(
          fit: StackFit.expand,
          children: [
            const IgnorePointer(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  gradient: LinearGradient(
                    begin: Alignment.topCenter,
                    end: Alignment.bottomCenter,
                    colors: [
                      Colors.black87,
                      Colors.transparent,
                      Colors.transparent,
                      Colors.black87,
                    ],
                    stops: [0, .25, .61, 1],
                  ),
                ),
              ),
            ),
            SafeArea(
              minimum: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              child: Column(
                children: [
                  Row(
                    children: [
                      IconButton(
                        tooltip: '返回',
                        onPressed: () => Navigator.maybePop(context),
                        icon: const Icon(Icons.arrow_back_rounded),
                      ),
                      Expanded(
                        child: Text(
                          widget.drama['title'] ?? '',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 17,
                            fontWeight: FontWeight.bold,
                          ),
                        ),
                      ),
                      VisualPrivacyToggle(_library),
                      if (_feedCapable && !_fullscreen)
                        IconButton(
                          tooltip: _feedMode ? '退出刷剧模式' : '进入刷剧模式',
                          onPressed: () => _switchFeedMode(!_feedMode),
                          icon: Icon(
                            _feedMode
                                ? Icons.view_agenda_outlined
                                : Icons.swipe_vertical_rounded,
                          ),
                        ),
                      if (ready) ...[
                        IconButton(
                          tooltip: '播放设置',
                          onPressed: _showOptions,
                          icon: const Icon(Icons.tune_rounded),
                        ),
                        IconButton(
                          tooltip: '锁定视频控件',
                          onPressed: () => _lock(true),
                          icon: const Icon(Icons.lock_open_rounded),
                        ),
                      ],
                    ],
                  ),
                  const Spacer(),
                  if (ready) ...[
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 12),
                      child: Row(
                        children: [
                          Expanded(
                            child: Text(
                              count > 1
                                  ? '$_index / $count · $_episode'
                                  : _episode,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                          ),
                          const SizedBox(width: 8),
                          Text('${clock(shown)} / ${clock(_duration)}'),
                        ],
                      ),
                    ),
                    _shortcuts(),
                    Slider(
                      activeColor: accent,
                      inactiveColor: Colors.white30,
                      value: shown.clamp(0, _duration).toDouble(),
                      max: _duration.toDouble(),
                      semanticFormatterCallback: (value) =>
                          clock(value.round()),
                      onChanged: (ms) => setState(() => _scrub = ms.round()),
                      onChangeEnd: _seek,
                    ),
                  ],
                  Wrap(
                    alignment: WrapAlignment.center,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      if (count > 1)
                        IconButton(
                          tooltip: '上一集',
                          onPressed: _index > 1
                              ? () => _pages.jumpToPage(_index - 2)
                              : null,
                          icon: const Icon(Icons.skip_previous_rounded),
                        ),
                      if (ready) ...[
                        IconButton(
                          tooltip: '快退 10 秒',
                          onPressed: () => _seek(
                            (_position - 10000).clamp(0, _duration).toDouble(),
                          ),
                          icon: const Icon(Icons.replay_10_rounded),
                        ),
                        IconButton(
                          tooltip: playing ? '暂停' : '播放',
                          onPressed: _toggle,
                          iconSize: 28,
                          icon: Icon(
                            playing
                                ? Icons.pause_rounded
                                : Icons.play_arrow_rounded,
                          ),
                        ),
                        IconButton(
                          tooltip: '快进 10 秒',
                          onPressed: () => _seek(
                            (_position + 10000).clamp(0, _duration).toDouble(),
                          ),
                          icon: const Icon(Icons.forward_10_rounded),
                        ),
                      ],
                      if (count > 1) ...[
                        IconButton(
                          tooltip: '下一集',
                          onPressed: _index < count
                              ? () => _pages.jumpToPage(_index)
                              : null,
                          icon: const Icon(Icons.skip_next_rounded),
                        ),
                        IconButton(
                          tooltip: '选集',
                          onPressed: _showEpisodes,
                          icon: const Icon(Icons.playlist_play_rounded),
                        ),
                      ],
                      IconButton(
                        tooltip: _fullscreen ? '退出全屏' : '全屏',
                        onPressed: () => _setFullscreen(!_fullscreen),
                        icon: Icon(
                          _fullscreen
                              ? Icons.fullscreen_exit_rounded
                              : Icons.fullscreen_rounded,
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _feedPlaceholder(int episode) {
    return Container(
      key: ValueKey('feed-placeholder-$episode'),
      color: Colors.black,
      alignment: Alignment.center,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          const CircularProgressIndicator(color: accent, strokeWidth: 2),
          const SizedBox(height: 12),
          Text('第 $episode 集', style: const TextStyle(color: Colors.white54)),
        ],
      ),
    );
  }

  Widget _currentPage() {
    final video = _video;
    final ready = video != null && _duration > 0;
    return Stack(
      fit: StackFit.expand,
      children: [
        GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: _locked ? null : () => _tapVideo(ready),
          child: Stack(
            fit: StackFit.expand,
            children: [
              if (ready)
                Center(
                  child: AspectRatio(
                    aspectRatio: video.value.aspectRatio,
                    child: PrivateVisual(
                      _library,
                      widget.drama['source'] ?? '',
                      child: VideoPlayer(video),
                    ),
                  ),
                ),
              if (ready && _hasComments)
                IgnorePointer(
                  ignoring: _locked,
                  child: Danmaku(
                    loader: _danmaku,
                    video: video,
                    session: _plan!['session'],
                    duration: _duration,
                    enabled: _comments,
                    scrubbing: _scrub != null,
                    size: _size,
                    opacity: _opacity,
                  ),
                ),
              if (!_failed && (!ready || video.value.isBuffering))
                Center(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const CircularProgressIndicator(
                        color: accent,
                        strokeWidth: 3,
                      ),
                      const SizedBox(height: 16),
                      Text(
                        _switching
                            ? '正在切换播放线路'
                            : ready
                            ? '正在缓冲'
                            : '正在加载 · $_episode',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                      ),
                    ],
                  ),
                ),
            ],
          ),
        ),
        if (!_locked) _controls(ready),
        if (_failed && !_locked) _error(),
        if (_locked)
          SafeArea(
            minimum: const EdgeInsets.all(12),
            child: Align(
              alignment: Alignment.centerRight,
              child: IconButton.filledTonal(
                tooltip: '解锁视频控件',
                focusNode: _unlockFocus,
                onPressed: () => _lock(false),
                icon: const Icon(Icons.lock_rounded),
              ),
            ),
          ),
        if (!_locked &&
            !_failed &&
            !_feedMode &&
            ready &&
            !video.value.isPlaying &&
            !video.value.isBuffering)
          Center(
            child: IconButton.filledTonal(
              style: IconButton.styleFrom(
                backgroundColor: Colors.black54,
                foregroundColor: Colors.white,
              ),
              tooltip: video.value.isCompleted ? '重新播放' : '继续播放',
              iconSize: 48,
              onPressed: _toggle,
              icon: Icon(
                video.value.isCompleted
                    ? Icons.replay_rounded
                    : Icons.play_arrow_rounded,
              ),
            ),
          ),
        if (_feedMode && _finished && !_failed)
          Positioned(
            left: 20,
            right: 20,
            bottom: 96,
            child: IgnorePointer(
              child: Center(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: Colors.black.withValues(alpha: .72),
                    borderRadius: BorderRadius.circular(20),
                  ),
                  child: const Padding(
                    padding: EdgeInsets.symmetric(horizontal: 16, vertical: 8),
                    child: Text('已看完全集'),
                  ),
                ),
              ),
            ),
          ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    if (widget.chapters.isEmpty) {
      return Scaffold(
        appBar: AppBar(),
        body: const Center(child: Text('暂无可播放的分集')),
      );
    }
    return PopScope(
      canPop: !_fullscreen,
      onPopInvokedWithResult: (popped, _) {
        if (popped) {
          _close();
        } else if (_fullscreen) {
          _setFullscreen(false);
        }
      },
      child: Theme(
        data: _theme,
        child: Scaffold(
          backgroundColor: Colors.black,
          body: PageView.builder(
            controller: _pages,
            scrollDirection: Axis.vertical,
            physics:
                _locked ||
                    (!_feedMode &&
                        (_fullscreen ||
                            MediaQuery.orientationOf(context) ==
                                Orientation.landscape))
                ? const NeverScrollableScrollPhysics()
                : null,
            itemCount: widget.chapters.length,
            onPageChanged: (page) => _select(page + 1),
            itemBuilder: (context, page) => page + 1 == _index
                ? _currentPage()
                : _feedMode
                ? _feedPlaceholder(page + 1)
                : Center(
                    child: Text(
                      widget.chapters[page]['title'] ?? '第 ${page + 1} 集',
                    ),
                  ),
          ),
        ),
      ),
    );
  }
}
