import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:playlet/core/core.dart';
import 'package:playlet/features/brand.dart';
import 'package:playlet/features/danmaku.dart';
import 'package:playlet/features/library.dart';
import 'package:playlet/features/player.dart';
// The video_player plugin exposes its test seam through its platform package.
// ignore: depend_on_referenced_packages
import 'package:video_player_platform_interface/video_player_platform_interface.dart';

class _Bridge extends Core {
  final calls = <(String, Json)>[];
  final prefs = <String, dynamic>{};
  late final first = Completer<Json>();
  bool delayed = false;
  bool restricted = false;
  bool decrypt = false;
  bool danmaku = false;
  List<int> planQualities = [540, 360];
  int? forcedPlanQuality;

  Iterable<Json> requests(String name) =>
      calls.where((c) => c.$1 == name).map((c) => c.$2);

  @override
  Future<dynamic> call(String action, [Json params = const {}]) async {
    calls.add((action, params));
    switch (action) {
      case 'localPlayback':
      case 'resolve':
        if (restricted) throw CoreError('受限', null);
        if (delayed && params['index'] == 1) return first.future;
        final requested = params['quality'] as int? ?? 0;
        final actual = planQualities.contains(requested)
            ? requested
            : (forcedPlanQuality ?? planQualities.first);
        return {
          'session': 's${params['index']}',
          'quality': actual,
          'qualities': planQualities,
          'url': 'http://127.0.0.1:8000/test.mp4',
          'format': 'mp4',
          if (danmaku) 'danmakuId': 'comments',
          if (decrypt)
            'decryptedUrl': 'http://127.0.0.1:8000/test.mp4?decrypt=1',
          'routeIndex': 0,
          'routeCount': 2,
        };
      case 'fallback':
        return {
          'session': params['playbackSession'],
          'url': 'http://127.0.0.1:8000/test.mp4',
          'format': 'hls',
          'routeIndex': 1,
          'routeCount': 2,
        };
      case 'library':
        return {
          'items': [
            for (final entry in prefs.entries)
              {
                'kind': 'preference',
                'key': entry.key,
                'value': {'value': entry.value},
              },
          ],
        };
      case 'danmaku':
        return {
          'items': [
            {'timeMs': 1000, 'text': '测试弹幕'},
          ],
        };
      case 'sources':
        return {'items': <dynamic>[]};
      case 'release':
        return true;
      case 'save':
        if (params['kind'] == 'preference' && params['key'] is String) {
          final value = params['value'];
          prefs[params['key'] as String] = value is Map
              ? value['value']
              : value;
        }
        return true;
      default:
        throw StateError(action);
    }
  }
}

class _Video extends VideoPlayerPlatform {
  final events = <StreamController<VideoEvent>>[];
  final disposed = <int>[];
  final seeks = <Duration>[];
  int plays = 0, pauses = 0;
  final uris = <String>[];
  final formatHints = <VideoFormat?>[];
  final speeds = <double>[];
  final volumes = <int, double>{};
  final volumesAtPlay = <double>[];
  Duration position = Duration.zero;

  @override
  Future<void> init() async {}
  @override
  Future<int> createWithOptions(VideoCreationOptions options) async {
    uris.add(options.dataSource.uri ?? '');
    formatHints.add(options.dataSource.formatHint);
    final stream = StreamController<VideoEvent>();
    events.add(stream);
    position = Duration.zero;
    stream.add(
      VideoEvent(
        eventType: VideoEventType.initialized,
        size: const Size(640, 360),
        duration: const Duration(seconds: 12),
      ),
    );
    return events.length - 1;
  }

  @override
  Stream<VideoEvent> videoEventsFor(int playerId) => events[playerId].stream;
  @override
  Future<void> dispose(int playerId) async {
    disposed.add(playerId);
    await events[playerId].close();
  }

  @override
  Future<void> play(int playerId) async {
    plays++;
    volumesAtPlay.add(volumes[playerId] ?? 1);
  }

  @override
  Future<void> pause(int playerId) async => pauses++;
  @override
  Future<void> setLooping(int playerId, bool looping) async {}
  @override
  Future<void> setPlaybackSpeed(int playerId, double speed) async {
    speeds.add(speed);
  }

  @override
  Future<void> setVolume(int playerId, double volume) async {
    volumes[playerId] = volume;
  }

  @override
  Future<void> setPreventsDisplaySleepDuringVideoPlayback(
    int playerId,
    bool prevents,
  ) async {}
  @override
  Future<void> seekTo(int playerId, Duration target) async {
    seeks.add(target);
    position = target;
  }

  @override
  Future<Duration> getPosition(int playerId) async => position;
  @override
  Widget buildView(int playerId) => const SizedBox.expand();
}

void main() {
  late _Bridge bridge;
  late _Video video;
  setUp(() {
    bridge = _Bridge();
    final original = VideoPlayerPlatform.instance;
    VideoPlayerPlatform.instance = video = _Video();
    addTearDown(() => VideoPlayerPlatform.instance = original);
  });

  Future<void> show(
    WidgetTester tester, {
    String? pageUrl,
    String source = 'playlet',
    int start = 6123,
    bool feed = false,
    bool restricted = false,
    bool offline = false,
    Map<String, Object> prefs = const {},
  }) async {
    tester.view.devicePixelRatio = 1;
    tester.view.physicalSize = const Size(360, 720);
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final library = Library(bridge, {});
    bridge.prefs.addAll(prefs);
    await library.load();
    if (feed || restricted) {
      library.sources = [
        {
          'id': source,
          'adult': restricted,
          'continuousFeed': feed,
          'available': true,
        },
      ];
    }
    await tester.pumpWidget(
      MaterialApp(
        home: Player(
          library: library,
          drama: {'id': '$source:1', 'source': source, 'title': '天光之间'},
          chapters: [
            for (int i = 1; i <= 2; i++)
              {'id': 'e$i', 'title': '第 $i 集', 'pageUrl': pageUrl},
          ],
          index: 1,
          positionMs: start,
          offline: offline,
        ),
      ),
    );
    await tester.pump();
  }

  Future<void> close(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox.shrink());
    // Let platform stream cancellation finish outside the fake animation clock.
    await tester.runAsync(() => Future<void>.delayed(Duration.zero));
    await tester.pump(const Duration(milliseconds: 350));
  }

  test('Danmaku clock interpolates samples and follows transport changes', () {
    final clock = DanmakuClock()..update(1000, 0, 1);
    expect(clock.position(16), 1016);
    expect(clock.position(99), 1099);
    clock.update(1093, 100, 1);
    expect(clock.position(100), 1100);
    expect(clock.position(116), closeTo(1116, 1));
    clock.update(1197, 200, 0);
    expect(clock.position(600), 1197);
    clock.update(600, 600, 0, reset: true);
    expect(clock.position(999), 600);
    clock.update(600, 1000, 2);
    expect(clock.position(1016), 632);
    expect(clock.position(1500), 1600);
    clock.update(8000, 1500, .5, reset: true);
    expect(clock.position(1516), 8008);
  });

  test('Danmaku stays in motion at sparse, irregular sample intervals', () {
    final clock = DanmakuClock()..update(0, 0, 1);
    const samples = {120: 106.0, 520: 498.0, 810: 808.0, 1430: 1424.0};
    var last = clock.position(0);
    for (var now = 10; now <= 1550; now += 10) {
      final sample = samples[now];
      if (sample != null) clock.update(sample, now.toDouble(), 1);
      final current = clock.position(now.toDouble());
      expect(current - last, inInclusiveRange(8.0 - 1e-8, 12.0 + 1e-8));
      last = current;
    }
    expect(last, closeTo(1550, 25));
    clock.update(1550, 1550, 0);
    clock.update(1560, 1570, 0);
    expect(clock.position(2000), 1560);
    clock.update(500, 2100, 0, reset: true);
    clock.update(500, 2300, .5);
    expect(clock.position(2700), 700);
    clock.update(700, 2700, 2);
    expect(clock.position(3100), 1500);
    expect(clock.position(6000), 3700);
  });

  testWidgets('Danmaku fetch is shared through transport changes', (
    tester,
  ) async {
    bridge.danmaku = true;
    await show(tester, start: 1800);
    await tester.pump(const Duration(milliseconds: 120));
    expect(find.byType(Danmaku), findsOneWidget);
    expect(bridge.requests('danmaku').single, {
      'playbackSession': 's1',
      'durationMs': 12000,
    });
    final slider = tester.widget<Slider>(find.byType(Slider).first);
    slider.onChanged!(1000);
    await tester.pump();
    slider.onChangeEnd!(1000);
    await tester.pump();
    await tester.tap(find.byTooltip('暂停'));
    await tester.pump();
    expect(bridge.requests('danmaku'), hasLength(1));
    await tester.tap(find.byTooltip('下一集'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 200));
    expect(bridge.requests('danmaku').last['playbackSession'], 's2');
    expect(bridge.requests('danmaku'), hasLength(2));
    await close(tester);
  });

  testWidgets('Default quality and speed apply to playback and new episodes', (
    tester,
  ) async {
    await show(tester, prefs: {'quality': 540, 'speed': 1.5});
    expect(bridge.requests('resolve').first['quality'], 540);
    expect(video.speeds, contains(1.5));
    expect(find.byTooltip('播放倍速').hitTestable(), findsOneWidget);
    expect(find.text('线路 1/2').hitTestable(), findsOneWidget);
    await tester.tap(find.byTooltip('清晰度'));
    await tester.pumpAndSettle();
    await tester.tap(
      find.byWidgetPredicate(
        (widget) => widget is CheckedPopupMenuItem<int> && widget.value == 360,
      ),
    );
    await tester.pumpAndSettle();
    expect(bridge.requests('resolve').last['quality'], 360);
    await tester.fling(find.byType(PageView), const Offset(0, -540), 900);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(bridge.requests('resolve').last['index'], 2);
    expect(bridge.requests('resolve').last['quality'], 540);
    expect(video.speeds.last, 1.5);
    await close(tester);
  });

  testWidgets(
    'volume starts muted and temporary changes survive route reloads',
    (tester) async {
      await show(tester, prefs: {'defaultVolume': 0});
      expect(video.volumesAtPlay.single, 0);
      await tester.tap(find.byTooltip('播放设置'));
      await tester.pumpAndSettle();
      final slider = find.descendant(
        of: find.byType(BottomSheet),
        matching: find.byType(Slider),
      );
      tester.widget<Slider>(slider).onChanged!(.35);
      await tester.pump();
      expect(video.volumes.values.last, .35);
      await tester.tapAt(const Offset(180, 100));
      await tester.pumpAndSettle();

      await tester.tap(find.byTooltip('清晰度'));
      await tester.pumpAndSettle();
      await tester.tap(
        find.byWidgetPredicate(
          (widget) =>
              widget is CheckedPopupMenuItem<int> && widget.value == 360,
        ),
      );
      await tester.pumpAndSettle();
      expect(video.volumes.values.last, .35);

      await tester.tap(find.text('线路 1/2'));
      await tester.pumpAndSettle();
      expect(bridge.requests('fallback'), isNotEmpty);
      expect(video.volumes.values.last, .35);

      await tester.fling(find.byType(PageView), const Offset(0, -540), 900);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(bridge.requests('resolve').last['index'], 2);
      expect(video.volumesAtPlay.last, .35);
      expect(bridge.prefs['defaultVolume'], 0);
      await close(tester);
    },
  );

  testWidgets('offline restricted playback starts with its own default', (
    tester,
  ) async {
    await show(
      tester,
      source: 'restricted',
      restricted: true,
      offline: true,
      prefs: {'defaultVolume': 35, 'restrictedDefaultVolume': 0},
    );
    expect(bridge.requests('localPlayback'), isNotEmpty);
    expect(video.volumesAtPlay.single, 0);
    await close(tester);
  });

  testWidgets(
    'restricted media stays covered in feed and fullscreen until disabled',
    (tester) async {
      await show(tester, source: 'restricted', restricted: true, feed: true);
      final filter = find.descendant(
        of: find.byType(PrivateVisual),
        matching: find.byType(ImageFiltered),
      );
      expect(tester.widget<ImageFiltered>(filter).enabled, isTrue);
      expect(find.byIcon(Icons.visibility_outlined), findsOneWidget);
      await close(tester);

      await show(tester, source: 'restricted', restricted: true);
      await tester.tap(find.byTooltip('全屏'));
      tester.view.physicalSize = const Size(640, 360);
      await tester.pumpAndSettle();
      expect(find.byTooltip('退出全屏'), findsOneWidget);
      expect(tester.widget<ImageFiltered>(filter).enabled, isTrue);
      await tester.tap(find.byTooltip('限制级画面模糊已开启'));
      await tester.pump();
      expect(tester.widget<ImageFiltered>(filter).enabled, isFalse);
      expect(find.byIcon(Icons.visibility_off_outlined), findsOneWidget);
      expect(bridge.prefs[Library.visualPrivacyKey], false);
      await close(tester);
    },
  );

  testWidgets('offline playback reads the saved device privacy setting', (
    tester,
  ) async {
    await show(
      tester,
      source: 'restricted',
      restricted: true,
      offline: true,
      prefs: {Library.visualPrivacyKey: false},
    );
    final filter = find.descendant(
      of: find.byType(PrivateVisual),
      matching: find.byType(ImageFiltered),
    );
    expect(tester.widget<ImageFiltered>(filter).enabled, isFalse);
    await tester.tap(find.byTooltip('限制级画面模糊已关闭'));
    await tester.pump();
    expect(tester.widget<ImageFiltered>(filter).enabled, isTrue);
    expect(bridge.prefs[Library.visualPrivacyKey], true);
    await close(tester);
  });

  testWidgets('invalid volume defaults to full volume before playback', (
    tester,
  ) async {
    await show(tester, prefs: {'defaultVolume': 80.5});
    expect(video.volumesAtPlay.single, 1);
    await close(tester);
  });

  testWidgets('Unavailable preferred quality displays the actual fallback', (
    tester,
  ) async {
    bridge.planQualities = [1080, 720, 540, 360];
    bridge.forcedPlanQuality = 1080;
    await show(tester, prefs: {'quality': 2160});
    expect(bridge.requests('resolve').first['quality'], 2160);
    expect(find.text('1080P'), findsOneWidget);
    expect(find.text('2160P'), findsNothing);
    await tester.tap(find.byTooltip('清晰度'));
    await tester.pumpAndSettle();
    final checked = tester.widgetList<CheckedPopupMenuItem<int>>(
      find.byType(CheckedPopupMenuItem<int>),
    );
    expect(checked.where((item) => item.checked).single.value, 1080);
    await close(tester);
  });

  testWidgets('Quality change holds position and forces a fresh plan', (
    tester,
  ) async {
    await show(tester);
    await tester.tap(find.byTooltip('清晰度'));
    await tester.pumpAndSettle();
    await tester.tap(
      find.byWidgetPredicate(
        (widget) => widget is CheckedPopupMenuItem<int> && widget.value == 360,
      ),
    );
    await tester.pumpAndSettle();
    expect(bridge.requests('resolve').last['quality'], 360);
    expect(bridge.requests('resolve').last['force'], true);
    expect(video.seeks.last.inMilliseconds, 6123);
    await close(tester);
  });

  testWidgets(
    'Fullscreen exposes speed and next route without opening settings',
    (tester) async {
      await show(tester);
      await tester.tap(find.byTooltip('全屏'));
      tester.view.physicalSize = const Size(640, 360);
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('播放倍速'));
      await tester.pumpAndSettle();
      await tester.tap(
        find.byWidgetPredicate(
          (widget) =>
              widget is CheckedPopupMenuItem<double> && widget.value == 1.25,
        ),
      );
      await tester.pumpAndSettle();
      expect(video.speeds.last, 1.25);
      await tester.tap(find.widgetWithText(TextButton, '线路 1/2'));
      await tester.pumpAndSettle();
      expect(bridge.requests('fallback'), hasLength(1));
      expect(find.text('线路 2/2'), findsOneWidget);
      await close(tester);
    },
  );

  testWidgets('Player uses the decrypted CENC route when present', (
    tester,
  ) async {
    bridge.decrypt = true;
    await show(tester);
    expect(video.uris, ['http://127.0.0.1:8000/test.mp4?decrypt=1']);
    await close(tester);
  });

  testWidgets('Offline progress uses the original index and chapter', (
    tester,
  ) async {
    await tester.pumpWidget(
      MaterialApp(
        home: Player(
          library: Library(bridge, {}),
          drama: const {'id': 'film'},
          chapters: const [
            {'id': 'ch9'},
          ],
          index: 9,
          positionMs: 500,
          offline: true,
        ),
      ),
    );
    await tester.pump();
    await close(tester);
    expect(bridge.requests('localPlayback').single['index'], 9);
    expect(bridge.requests('localPlayback').single['chapter']['id'], 'ch9');
    expect(bridge.requests('save').last['value']['index'], 9);
    expect(bridge.requests('resolve'), isEmpty);
  });

  testWidgets(
    'Player resumes, seeks, saves exact progress and releases on exit',
    (tester) async {
      await show(tester);
      expect(video.seeks.single.inMilliseconds, 6123);
      await tester.tap(find.byTooltip('暂停'));
      await tester.pump();
      await tester.tapAt(tester.getCenter(find.byType(Slider)));
      await tester.pump();
      expect(video.seeks.last.inMilliseconds, 6000);
      video.position = const Duration(milliseconds: 7589);
      await close(tester);
      final save = bridge.requests('save').last;
      expect(save['key'], 'e1');
      expect(save['value'], {
        'drama': {'id': 'playlet:1', 'source': 'playlet', 'title': '天光之间'},
        'index': 1,
        'chapterId': 'e1',
        'positionMs': 7589,
        'durationMs': 12000,
      });
      expect(bridge.requests('release').single['playbackSession'], 's1');
      expect(video.disposed, [0]);
    },
  );

  testWidgets(
    'Player retries a failing route at the same millisecond and advances on completion',
    (tester) async {
      await show(tester);
      video.events.single.addError(
        PlatformException(code: 'video', message: 'failed'),
      );
      await tester.pump();
      expect(bridge.requests('fallback').single['playbackSession'], 's1');
      expect(video.uris[1], video.uris[0]);
      expect(video.formatHints, [null, VideoFormat.hls]);
      expect(bridge.requests('release'), isEmpty);
      expect(video.seeks.map((d) => d.inMilliseconds), [6123, 6123]);
      video.events.last.add(VideoEvent(eventType: VideoEventType.completed));
      await tester.pump();
      expect(bridge.requests('resolve').last['index'], 2);
      expect(bridge.requests('save').last['value']['positionMs'], 12000);
      await close(tester);
      expect(bridge.requests('release').map((p) => p['playbackSession']), [
        's1',
        's2',
      ]);
      expect(video.disposed, [0, 1, 2]);
    },
  );

  testWidgets(
    'Player swipes vertically and releases a late resolve after exit',
    (tester) async {
      bridge.delayed = true;
      await show(tester);
      await tester.fling(find.byType(PageView), const Offset(0, -540), 900);
      // An unresolved page has an indeterminate progress animation.
      for (var frame = 0; frame < 15; frame++) {
        await tester.pump(const Duration(milliseconds: 50));
      }
      expect(bridge.requests('resolve').last['index'], 2);
      await close(tester);
      bridge.first.complete({
        'session': 'late',
        'url': 'http://127.0.0.1:8000/stale.mp4',
      });
      await tester.pump();
      expect(bridge.requests('release').map((p) => p['playbackSession']), [
        's2',
        'late',
      ]);
      expect(video.events, hasLength(1));
    },
  );

  testWidgets(
    'Hongguo feed hides controls, swipes to preloaded episode and finishes',
    (tester) async {
      await show(tester, source: 'hongguo', feed: true);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 50));
      expect(find.byTooltip('返回').hitTestable(), findsNothing);
      expect(find.text('1 / 2 · 第 1 集'), findsOneWidget);
      await tester.tapAt(const Offset(180, 360));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 200));
      expect(find.byTooltip('退出刷剧模式').hitTestable(), findsOneWidget);
      await tester.tapAt(const Offset(180, 360));
      await tester.pump();
      expect(find.byTooltip('播放').hitTestable(), findsOneWidget);
      await tester.tapAt(const Offset(180, 360));
      await tester.pump();
      await tester.pump(const Duration(seconds: 3, milliseconds: 100));
      expect(find.byTooltip('退出刷剧模式').hitTestable(), findsNothing);
      expect(bridge.requests('resolve').map((p) => p['index']).toList(), [
        1,
        2,
      ]);
      await tester.fling(find.byType(PageView), const Offset(0, -540), 900);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(bridge.requests('resolve').map((p) => p['index']).toList(), [
        1,
        2,
      ]);
      expect(find.byKey(const ValueKey('feed-placeholder-1')), findsOneWidget);
      expect(find.text('2 / 2 · 第 2 集'), findsOneWidget);
      await tester.pumpAndSettle();
      video.events.last.add(VideoEvent(eventType: VideoEventType.completed));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 200));
      expect(find.text('已看完全集'), findsOneWidget);
      expect(find.byTooltip('退出刷剧模式').hitTestable(), findsOneWidget);
      await close(tester);
      expect(bridge.requests('release').map((p) => p['playbackSession']), [
        's1',
        's2',
      ]);
    },
  );

  testWidgets('Feed source can switch between feed and standard controls', (
    tester,
  ) async {
    await show(tester, source: 'hongguo', feed: true);
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.byTooltip('退出刷剧模式'), findsOneWidget);
    await tester.tapAt(const Offset(180, 360));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(find.byTooltip('退出刷剧模式'));
    await tester.pump();
    expect(find.byTooltip('退出刷剧模式'), findsNothing);
    expect(find.byTooltip('进入刷剧模式'), findsOneWidget);
    expect(find.byTooltip('进入刷剧模式').hitTestable(), findsOneWidget);
    await tester.tap(find.byTooltip('进入刷剧模式'));
    await tester.pump();
    expect(find.byTooltip('退出刷剧模式'), findsOneWidget);
    await close(tester);
  });

  testWidgets(
    'First tap reveals controls, second pauses and video lock blocks input',
    (tester) async {
      await show(tester, source: 'hongguo', feed: true);
      await tester.pump(const Duration(milliseconds: 220));
      final pauses = video.pauses;
      expect(find.byTooltip('播放倍速').hitTestable(), findsNothing);
      await tester.tapAt(const Offset(180, 360));
      await tester.pump();
      expect(video.pauses, pauses);
      expect(find.byTooltip('播放倍速').hitTestable(), findsOneWidget);
      await tester.tapAt(const Offset(180, 360));
      await tester.pump();
      expect(video.pauses, pauses + 1);
      final plays = video.plays;
      await tester.tapAt(const Offset(180, 360));
      await tester.pump();
      expect(video.plays, plays + 1);
      await tester.tap(find.byTooltip('锁定视频控件'));
      await tester.pump();
      final seeks = video.seeks.length;
      expect(find.byType(Slider), findsNothing);
      await tester.tapAt(const Offset(180, 360));
      await tester.fling(find.byType(PageView), const Offset(0, -500), 900);
      await tester.pump();
      expect(video.pauses, pauses + 1);
      expect(video.seeks, hasLength(seeks));
      expect(find.text('2 / 2 · 第 2 集'), findsNothing);
      await tester.tap(find.byTooltip('解锁视频控件'));
      await tester.pump();
      final slider = tester.widget<Slider>(find.byType(Slider));
      slider.onChanged!(1000);
      slider.onChanged!(2500);
      await tester.pump();
      expect(video.seeks, hasLength(seeks));
      slider.onChangeEnd!(2500);
      await tester.pump();
      expect(video.seeks, hasLength(seeks + 1));
      expect(video.seeks.last.inMilliseconds, 2500);
      await close(tester);
    },
  );

  testWidgets('Fullscreen lock stays on during automatic episode advance', (
    tester,
  ) async {
    await show(tester);
    await tester.tap(find.byTooltip('全屏'));
    tester.view.physicalSize = const Size(720, 360);
    await tester.pump();
    await tester.tap(find.byTooltip('锁定视频控件'));
    await tester.pump();
    expect(find.byTooltip('解锁视频控件'), findsOneWidget);
    expect(find.byTooltip('退出全屏'), findsNothing);
    video.events.first.add(VideoEvent(eventType: VideoEventType.completed));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 200));
    expect(bridge.requests('resolve').last['index'], 2);
    expect(find.byTooltip('解锁视频控件'), findsOneWidget);
    await tester.tap(find.byTooltip('解锁视频控件'));
    await tester.pump();
    expect(find.byTooltip('退出全屏').hitTestable(), findsOneWidget);
    await close(tester);
  });

  testWidgets(
    'Player offers only validated official Hongguo pages on failure',
    (tester) async {
      bridge.restricted = true;
      const valid = '$hongguoOrigin/player/123/video_1-abc';
      for (final (source, url) in [
        ('hongguo', valid),
        ('other', valid),
        ('supjav', 'https://supjav.com/zh/1234.html'),
        ('hongguo', '$valid?redirect=bad'),
        ('hongguo', '$hongguoOrigin.evil.example/player/123/a'),
      ]) {
        await show(tester, source: source, pageUrl: url);
        expect(
          find.text('前往红果观看'),
          source == 'hongguo' && url == valid ? findsOneWidget : findsNothing,
        );
        expect(find.text('在 SupJav 官网观看'), findsNothing);
        await tester.tap(find.text('重试'));
        await tester.pump();
        expect(bridge.requests('resolve').last['force'], true);
        await close(tester);
      }
    },
  );
}
