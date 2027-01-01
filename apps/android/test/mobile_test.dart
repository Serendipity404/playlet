import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:playlet/core/core.dart';
import 'package:playlet/features/settings.dart';
import 'package:playlet/features/source_session_ui.dart';
import 'package:playlet/main.dart';

const drama = <String, dynamic>{
  'id': 'hongguo:1',
  'source': 'hongguo',
  'title': '远山',
  'episodes': 2,
  'cover': 'poster',
};
const film = <String, dynamic>{
  'id': 'playlet:light',
  'source': 'playlet',
  'title': '天光之间',
  'episodes': 2,
};

class FakeCore extends Core {
  bool first = false, admin = true;
  bool familyMode = false, refuseRecovery = false, failLibraryOnce = false;
  Json release = {'available': false};
  @override
  bool get family => familyMode;
  final custom = <Json>[];
  bool adultConfigured = false, adultUnlocked = false;
  String adultPin = '1234';
  final calls = <Json>[];
  final records = <Json>[];
  final installed = <Json>[];
  final repositories = <Json>[
    {
      'id': 'official',
      'name': '官方站源仓库',
      'url': 'https://raw.githubusercontent.com/Serendipity404/playlet-sources/main/catalogs/public.json',
      'enabled': true,
      'official': true,
    },
  ];
  final storeItems = <Json>[
    {
      'id': 'studio',
      'name': '云端模块',
      'version': '1',
      'adult': false,
      'origin': 'official',
      'repositoryId': 'official',
      'repositoryName': '官方站源仓库',
      'installed': false,
      'updateAvailable': false,
      'disabled': false,
      'hosts': ['api.example.org'],
    },
  ];
  final proxy = <String, dynamic>{
    'profiles': <Json>[],
    'default': '',
    'routes': <String, String>{},
  };
  final slow = Completer<Json>();
  final catalogPages = <int, Json>{};
  int? failCatalogPage;
  Json last(String action) => calls.lastWhere((c) => c['action'] == action);
  bool get adultAllowed => !familyMode && adultUnlocked;
  Json adultState() => {
    'channel': familyMode ? 'family' : 'personal',
    'family': familyMode,
    'configured': adultConfigured,
    'unlocked': adultAllowed,
  };
  Json proxyState() => {
    'profiles': [
      for (final profile in proxy['profiles'] as List<Json>) {...profile},
    ],
    'default': proxy['default'],
    'routes': {...proxy['routes'] as Map<String, String>},
  };
  Json storeResponse() => {
    'items': [
      for (final item in storeItems)
        if (item['adult'] != true || adultAllowed) {...item},
    ],
    'repositories': [
      for (final repository in repositories)
        if (repository['id'] != 'official-adult' || adultAllowed)
          {...repository},
    ],
    'warnings': <String>[],
  };
  @override
  Future<Json> init({Directory? directory}) async => {
    'hasUsers': !first,
    'channel': familyMode ? 'family' : 'personal',
  };
  @override
  Future<dynamic> call(String action, [Json params = const {}]) async {
    calls.add({'action': action, ...params});
    switch (action) {
      case 'login':
      case 'register':
        return {
          'session': 'active',
          'user': {'admin': admin, 'name': params['name']},
          'credential': 'stored-login',
        };
      case 'restoreSession':
        if (refuseRecovery) throw CoreError('请重新登录', 'session_invalid');
        return {
          'session': 'restored',
          'user': {'admin': admin, 'name': '用户'},
        };
      case 'syncStatus':
      case 'syncCancel':
        return {'state': 'idle'};
      case 'syncJoin':
        return {'state': 'confirm', 'check': '123456'};
      case 'syncConfirm':
        return {'state': 'done'};
      case 'library':
        if (failLibraryOnce) {
          failLibraryOnce = false;
          throw CoreError('片库暂时无法读取', null);
        }
        return {
          'items': [...records],
        };
      case 'save':
      case 'forget':
        records.removeWhere(
          (r) => r['kind'] == params['kind'] && r['key'] == params['key'],
        );
        if (action == 'save') records.insert(0, params);
        return true;
      case 'sources':
        return {
          'items': [
            {'id': 'hongguo', 'name': '红果', 'available': true, 'search': true},
            {'id': 'playlet', 'name': '放映室', 'available': true, 'search': true},
          ],
        };
      case 'categories':
        return {
          'items': [
            {'id': 'love', 'name': '爱情'},
          ],
        };
      case 'rankingBoards':
        return {
          'items': [
            {'id': 'hot', 'source': 'hongguo', 'name': '热播榜'},
          ],
        };
      case 'rankings':
        return {
          'items': [
            {'rank': 1, 'drama': drama, 'metric': '人气 888'},
          ],
        };
      case 'catalog':
        if (params['source'] == 'playlet') {
          return {
            'items': [film],
          };
        }
        if (params['query'] == '慢') return slow.future;
        if (failCatalogPage == params['page']) {
          failCatalogPage = null;
          throw CoreError('续页暂时失败', null);
        }
        final fixture = catalogPages[params['page']];
        if (fixture != null) return fixture;
        if (params['page'] == 2) {
          return {
            'items': [
              {...drama, 'id': 'hongguo:2', 'title': '近水'},
            ],
          };
        }
        return {
          'items': [drama],
          'hasMore': true,
        };
      case 'cover':
        throw CoreError('封面不可用', null);
      case 'detail':
        return {
          'drama': params['drama'],
          'chapters': [
            {'id': 'b', 'title': '第一个章节'},
            {'id': 'a', 'title': '第二个章节'},
          ],
        };
      case 'followCheck':
        return {
          'drama': {...drama, 'episodes': 5},
        };
      case 'customSources':
        return [...custom];
      case 'addSource':
        final source = {'id': 'mac-1', ...params};
        custom.add(source);
        return source;
      case 'removeSource':
        custom.removeWhere((s) => s['id'] == params['id']);
        return true;
      case 'modules':
        return {
          'items': [
            for (final item in installed)
              if (item['adult'] != true || adultAllowed) item,
          ],
        };
      case 'moduleStore':
      case 'refreshCatalog':
        return storeResponse();
      case 'moduleRepositories':
        return {
          'items': [...repositories],
        };
      case 'addModuleRepository':
        if (params['name'] == '失败仓库') {
          throw CoreError('同名或同地址的仓库已存在', null);
        }
        final repo = {
          'id': 'repo-${repositories.length}',
          'name': params['name'],
          'url': params['url'],
          'enabled': true,
        };
        repositories.add(repo);
        return {
          'items': [...repositories],
          'repository': repo,
        };
      case 'removeModuleRepository':
        repositories.removeWhere((r) => r['id'] == params['source']);
        return {
          'items': [...repositories],
        };
      case 'setModuleRepositoryEnabled':
        for (final repo in repositories) {
          if (repo['id'] == params['source']) {
            repo['enabled'] = params['enabled'];
          }
        }
        return {
          'items': [...repositories],
        };
      case 'enableModule':
      case 'disableModule':
        final enabled = action == 'enableModule';
        final source = params['source'];
        final existing = installed.where((m) => m['id'] == source).toList();
        if (existing.isEmpty) {
          installed.add({
            'id': source,
            'name': source,
            'version': '1',
            'enabled': enabled,
          });
        } else {
          existing.first['enabled'] = enabled;
        }
        return {
          'enabled': enabled,
          'modules': [...installed],
          'sources': const [],
        };
      case 'prepareModule':
        final id = params['source'];
        if (id == 'broken') throw CoreError('下载超时', null);
        final item = storeItems.singleWhere((m) => m['id'] == id);
        if (item['adult'] == true && !adultAllowed) {
          throw CoreError('请先解锁限制级站源', null);
        }
        if (item['repositoryId'] != null &&
            params['repo'] != null &&
            params['repo'] != item['repositoryId']) {
          throw CoreError('站源不存在', null);
        }
        return {
          ...item,
          'token': 'approved-$id',
          'hosts': item['hosts'] ?? [],
          'capabilities': item['capabilities'] ?? [],
        };
      case 'installModule':
        final item = storeItems.singleWhere(
          (m) => 'approved-${m['id']}' == params['token'],
        );
        installed.removeWhere((m) => m['id'] == item['id']);
        installed.add({...item, 'enabled': true});
        return {
          'source': item['id'],
          'modules': [...installed],
          'sources': const [],
        };
      case 'uninstallModule':
        installed.removeWhere((m) => m['id'] == params['source']);
        return true;
      case 'exportModule':
        final id = params['source'];
        return {
          'source': id,
          'name': id,
          'version': '1',
          'filename': '$id.zip',
          'zip': base64Encode([1, 2, 3]),
        };
      case 'adultStatus':
        return adultState();
      case 'adultSetup':
        if (familyMode) throw CoreError('家庭版不提供限制级站源', null);
        adultConfigured = true;
        adultUnlocked = params['confirm18'] == true;
        adultPin = params['pin'];
        return adultState();
      case 'adultUnlock':
        if (familyMode) throw CoreError('家庭版不提供限制级站源', null);
        if (params['confirm18'] != true) {
          throw CoreError('请先确认已满 18 周岁', null);
        }
        if (params['pin'] != adultPin) throw CoreError('PIN 错误', null);
        adultUnlocked = true;
        return adultState();
      case 'adultLock':
        adultUnlocked = false;
        return adultState();
      case 'proxyState':
        return proxyState();
      case 'saveProxy':
        final profiles = proxy['profiles'] as List<Json>;
        final existingIndex = profiles.indexWhere(
          (p) => p['id'] == params['id'],
        );
        final id = params['id'] ?? 'p${profiles.length + 1}';
        final hasAuth = params['password'] != null
            ? '${params['password']}'.isNotEmpty
            : existingIndex >= 0 && profiles[existingIndex]['hasAuth'] == true;
        final profile = <String, dynamic>{
          'id': id,
          'name': params['name'],
          'protocol': params['protocol'],
          'host': params['host'],
          'port': params['port'],
          'username': params['username'] ?? '',
          'hasAuth': hasAuth,
        };
        if (existingIndex >= 0) {
          profiles[existingIndex] = profile;
        } else {
          profiles.add(profile);
        }
        return {'profile': profile, 'state': proxyState()};
      case 'deleteProxy':
        final profiles = proxy['profiles'] as List<Json>;
        profiles.removeWhere((p) => p['id'] == params['id']);
        if (proxy['default'] == params['id']) proxy['default'] = '';
        final routes = proxy['routes'] as Map<String, String>;
        for (final key in routes.keys.toList()) {
          if (routes[key] == 'profile:${params['id']}') {
            routes[key] = 'inherit';
          }
        }
        return proxyState();
      case 'setDefaultProxy':
        proxy['default'] = params['id'] ?? '';
        return proxyState();
      case 'setSourceProxy':
        (proxy['routes'] as Map<String, String>)['${params['source']}'] =
            '${params['route']}';
        return proxyState();
      case 'testProxy':
        final profiles = proxy['profiles'] as List<Json>;
        final profile = profiles
            .where((p) => p['id'] == params['id'])
            .firstOrNull;
        if (profile == null || profile['host'] == 'bad.example') {
          return {
            'result': {
              'ok': false,
              'status': 0,
              'latencyMs': 42,
              'error': '代理连接被拒绝',
            },
          };
        }
        return {
          'result': {
            'ok': true,
            'status': 200,
            'latencyMs': 42,
            'ip': '203.0.113.9',
          },
        };
      case 'checkUpdate':
        return release;
      case 'sourceSessionStatus':
        return {'verified': false};
      case 'sourceSessionSave':
        return {'verified': adultUnlocked};
      case 'logout':
      case 'cancelRead':
        return true;
      default:
        throw StateError(action);
    }
  }
}

class RecordingCore extends Core {
  RecordingCore({super.family});
  Json captured = const {};
  @override
  Future<dynamic> call(String action, [Json params = const {}]) async {
    captured = {'action': action, ...params};
    return {'hasUsers': false, 'channel': family ? 'family' : 'personal'};
  }
}

Future<void> tap(WidgetTester tester, Finder finder) async {
  await tester.ensureVisible(finder);
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

Future<void> revealSetting(
  WidgetTester tester,
  String label, {
  double delta = 250,
}) => tester.scrollUntilVisible(
  find.text(label),
  delta,
  scrollable: find.descendant(
    of: find.byType(Settings),
    matching: find.byType(Scrollable),
  ),
);

Future<void> enter(WidgetTester t, FakeCore core) async {
  await t.binding.setSurfaceSize(const Size(390, 844));
  addTearDown(() => t.binding.setSurfaceSize(null));
  await t.pumpWidget(MainApp(bridge: core));
  await t.pumpAndSettle();
  await t.enterText(find.byType(TextField).first, '用户');
  await t.enterText(find.byType(TextField).last, '我的密码1234');
  await tap(t, find.text(core.first ? '注册并进入' : '登录'));
  expect(core.session, 'active');
  expect(find.text('天光之间'), findsOneWidget);
  expect(find.text('远山'), findsOneWidget);
}

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));

  testWidgets('startup offers a newer package in About Playlet', (t) async {
    const channel = MethodChannel('app.playlet/about');
    final messenger = t.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (_) async => '1.0.6');
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final core = FakeCore()
      ..release = {
        'available': true,
        'version': '1.0.7',
        'assetUrl': 'https://github.com/Serendipity404/playlet/releases/download/v1.0.7/Playlet-1.0.7-android-arm64-x64.apk',
      };
    await enter(t, core);
    expect(find.text('Playlet 1.0.7 已发布'), findsOneWidget);
    await tap(t, find.text('查看更新'));
    expect(find.text('关于 Playlet'), findsOneWidget);
    expect(find.text('1.0.6'), findsOneWidget);
    expect(find.text('Serendipity404'), findsOneWidget);
    expect(find.text('打开手机安装包下载页'), findsOneWidget);
    await tap(t, find.text('检查更新'));
    expect(core.last('checkUpdate'), {
      'action': 'checkUpdate',
      'version': '1.0.6',
      'manual': true,
    });
  });

  testWidgets('verification retries its caller only after saving', (t) async {
    const channel = MethodChannel('app.playlet/source_verify');
    final messenger = t.binding.defaultBinaryMessenger;
    var cancelled = true;
    messenger.setMockMethodCallHandler(channel, (_) async {
      if (cancelled) throw PlatformException(code: 'cancelled');
      return {'cookie': 'fixture=test', 'userAgent': 'fixture'};
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final core = FakeCore();
    var retried = 0;
    await t.pumpWidget(
      MaterialApp(
        home: Builder(
          builder: (context) => Scaffold(
            body: TextButton(
              onPressed: () async {
                if (await showSourceVerificationDialog(
                  context,
                  core,
                  'supjav',
                )) {
                  retried++;
                }
              },
              child: const Text('当前站源'),
            ),
          ),
        ),
      ),
    );
    await tap(t, find.text('当前站源'));
    final open = find.text('打开 SupJav 官网验证');
    await tap(t, open);
    expect(find.text('已取消官网验证'), findsOneWidget);
    expect(retried, 0);
    expect(
      core.calls.where((call) => call['action'] == 'sourceSessionSave'),
      isEmpty,
    );

    cancelled = false;
    await tap(t, open);
    expect(find.text('验证会话未保存，请重新完成验证'), findsOneWidget);
    expect(retried, 0);

    core.adultUnlocked = true;
    await tap(t, open);
    expect(core.last('sourceSessionSave')['source'], 'supjav');
    expect(retried, 1);
    expect(find.text('当前站源'), findsOneWidget);
    expect(open, findsNothing);
  });

  testWidgets('restores saved login and retries a temporary library failure', (
    t,
  ) async {
    FlutterSecureStorage.setMockInitialValues({'login.personal': 'saved'});
    final core = FakeCore()..failLibraryOnce = true;
    await t.pumpWidget(MainApp(bridge: core));
    await t.pumpAndSettle();
    expect(find.text('片库暂时无法读取'), findsOneWidget);
    expect(core.last('restoreSession')['credential'], 'saved');
    expect(find.byType(TextField), findsNothing);
    await tap(t, find.text('重试'));
    expect(core.session, 'restored');
    expect(find.text('远山'), findsOneWidget);
    expect(
      core.calls.where((c) => c['action'] == 'restoreSession'),
      hasLength(1),
    );
  });

  testWidgets('clears a revoked login and separates the family vault', (
    t,
  ) async {
    FlutterSecureStorage.setMockInitialValues({'login.personal': 'revoked'});
    final family = FakeCore()..familyMode = true;
    await t.pumpWidget(MainApp(key: const ValueKey('family'), bridge: family));
    await t.pumpAndSettle();
    expect(family.calls.where((c) => c['action'] == 'restoreSession'), isEmpty);
    final personal = FakeCore()..refuseRecovery = true;
    await t.pumpWidget(
      MainApp(key: const ValueKey('personal'), bridge: personal),
    );
    await t.pumpAndSettle();
    expect(personal.last('restoreSession')['credential'], 'revoked');
    expect(
      await const FlutterSecureStorage().read(key: 'login.personal'),
      isNull,
    );
    expect(find.text('登录'), findsOneWidget);
  });

  testWidgets('first registration, source and theme preferences, logout', (
    t,
  ) async {
    final core = FakeCore()..first = true;
    await enter(t, core);
    expect(core.last('register')['name'], '用户');
    await tap(t, find.text('红果'));
    await tap(t, find.text('放映室'));
    expect(core.last('save')['value'], {'value': 'playlet'});
    expect(find.text('远山'), findsNothing);
    await tap(t, find.text('我的'));
    await tap(t, find.text('浅色模式'));
    expect(core.last('save')['value'], {'value': 'light'});
    expect(
      Theme.of(t.element(find.text('我的').first)).brightness,
      Brightness.light,
    );
    await revealSetting(t, '退出登录');
    await tap(t, find.text('退出登录'));
    expect(core.session, isEmpty);
    expect(find.text('登录'), findsOneWidget);
  });
  testWidgets('playback defaults save quality, speed and volume preferences', (
    t,
  ) async {
    final core = FakeCore();
    await enter(t, core);
    await tap(t, find.text('我的'));
    await tap(t, find.text('默认清晰度'));
    await tap(t, find.text('720P'));
    expect(core.last('save'), {
      'action': 'save',
      'kind': 'preference',
      'key': 'quality',
      'value': {'value': 720},
    });
    expect(find.text('720P'), findsOneWidget);
    await tap(t, find.text('默认倍速'));
    await tap(t, find.text('1.5×').last);
    expect(core.last('save'), {
      'action': 'save',
      'kind': 'preference',
      'key': 'speed',
      'value': {'value': 1.5},
    });
    expect(find.text('1.5×'), findsOneWidget);
    await tap(t, find.text('常规站源默认音量'));
    expect(find.text('常规站源默认音量 · 100%'), findsOneWidget);
    t.widget<Slider>(find.byType(Slider)).onChanged!(35);
    await t.pump();
    await tap(t, find.text('保存默认音量'));
    expect(core.last('save'), {
      'action': 'save',
      'kind': 'preference',
      'key': 'defaultVolume',
      'value': {'value': 35},
    });
    expect(find.text('35%'), findsWidgets);
    await tap(t, find.text('限制级站源默认音量'));
    t.widget<Slider>(find.byType(Slider)).onChanged!(0);
    await t.pump();
    await tap(t, find.text('保存默认音量'));
    expect(core.last('save'), {
      'action': 'save',
      'kind': 'preference',
      'key': 'restrictedDefaultVolume',
      'value': {'value': 0},
    });
    expect(find.text('35%'), findsOneWidget);
    expect(find.text('0%'), findsOneWidget);
  });

  testWidgets('Sync checks both devices before refreshing the library', (
    t,
  ) async {
    final core = FakeCore();
    await enter(t, core);
    await tap(t, find.text('我的'));
    await tap(t, find.text('局域网同步'));
    await t.enterText(find.byType(TextField), ' sample ');
    await t.pump();
    await tap(t, find.text('加入同步'));
    expect(core.last('syncJoin')['code'], 'sample');
    expect(find.text('123456'), findsOneWidget);
    expect(core.calls.any((c) => c['action'] == 'syncConfirm'), false);
    await tap(t, find.text('安全码一致，确认同步'));
    expect(find.text('同步完成'), findsOneWidget);
    expect(core.calls.last['action'], 'library');
  });

  testWidgets('category, query cancellation, paging and rankings', (t) async {
    final core = FakeCore();
    await enter(t, core);
    await tap(t, find.text('爱情'));
    expect(core.last('catalog')['category'], 'love');
    await t.enterText(find.byType(TextField), '慢');
    await t.testTextInput.receiveAction(TextInputAction.search);
    await t.pump();
    final slowId = core.last('catalog')['readId'];
    await t.enterText(find.byType(TextField), '  山  ');
    await t.testTextInput.receiveAction(TextInputAction.search);
    await t.pumpAndSettle();
    expect(core.last('cancelRead')['readId'], slowId);
    expect(core.last('catalog')['category'], '');
    expect(core.last('catalog')['query'], '山');
    core.slow.complete({'items': []});
    await t.pumpAndSettle();
    final controller = t
        .widget<CustomScrollView>(find.byType(CustomScrollView))
        .controller!;
    controller.jumpTo(controller.position.maxScrollExtent);
    await t.pumpAndSettle();
    expect(core.last('catalog')['page'], 2);
    expect(find.text('近水'), findsOneWidget);
    await tap(t, find.text('榜单'));
    await tap(t, find.text('热播榜'));
    expect(core.last('rankings')['board'], 'hot');
    expect(find.text('TOP 1'), findsOneWidget);
  });
  testWidgets('automatically appends at the bottom and retries the same page', (
    t,
  ) async {
    final core = FakeCore()
      ..failCatalogPage = 2
      ..catalogPages[1] = {
        'items': [
          drama,
          for (var i = 2; i < 32; i++)
            {...drama, 'id': 'hongguo:$i', 'title': '剧目 $i'},
        ],
        'hasMore': true,
      }
      ..catalogPages[2] = {
        'items': [
          {...drama, 'id': 'hongguo:31', 'title': '重复剧目'},
          {...drama, 'id': 'hongguo:32', 'title': '最新剧目'},
        ],
        'hasMore': false,
      };
    await enter(t, core);
    expect(core.last('catalog')['page'], 1);
    final controller = t
        .widget<CustomScrollView>(find.byType(CustomScrollView))
        .controller!;
    controller.jumpTo(controller.position.maxScrollExtent);
    await t.pumpAndSettle();
    controller.jumpTo(controller.position.maxScrollExtent);
    await t.pumpAndSettle();
    expect(find.text('剧目 31'), findsOneWidget);
    expect(find.text('续页暂时失败'), findsOneWidget);
    await tap(t, find.text('重试'));
    controller.jumpTo(controller.position.maxScrollExtent);
    await t.pumpAndSettle();
    expect(find.text('剧目 31'), findsOneWidget);
    expect(find.text('最新剧目'), findsOneWidget);
    expect(find.text('重复剧目'), findsNothing);
    expect(
      core.calls
          .where((c) => c['action'] == 'catalog' && c['source'] == 'hongguo')
          .map((c) => c['page']),
      [1, 2, 2],
    );
  });

  testWidgets(
    'Refresh always reloads page one, replaces the list and keeps it on failure',
    (t) async {
      final core = FakeCore();
      Map<String, Object?> batch(String label, {bool includeDrama = false}) => {
        'items': [
          if (includeDrama) drama,
          for (var index = 0; index < 1; index++)
            {
              ...drama,
              'id': 'hongguo:$label-$index',
              'title': '$label 推荐 $index',
            },
        ],
        'totalPages': 4,
        'hasMore': false,
      };
      core.catalogPages[1] = batch('第 1 批', includeDrama: true);
      await enter(t, core);
      expect(find.text('远山'), findsOneWidget);
      Future<void> refresh() async {
        final indicator = t.widget<RefreshIndicator>(
          find.byType(RefreshIndicator),
        );
        await indicator.onRefresh();
        await t.pumpAndSettle();
      }

      core.catalogPages[1] = batch('第 2 批');
      await refresh();
      expect(core.last('catalog')['page'], 1);
      expect(find.text('第 2 批 推荐 0'), findsOneWidget);
      expect(find.text('远山'), findsNothing);
      expect(find.text('第 1 批 推荐 0'), findsNothing);

      core.catalogPages[1] = batch('第 3 批');
      await refresh();
      expect(core.last('catalog')['page'], 1);
      expect(find.text('第 3 批 推荐 0'), findsOneWidget);
      expect(find.text('第 2 批 推荐 0'), findsNothing);

      core.failCatalogPage = 1;
      await refresh();
      expect(find.text('续页暂时失败'), findsOneWidget);
      expect(find.text('第 3 批 推荐 0'), findsOneWidget);
      core.catalogPages[1] = batch('第 4 批');
      await t.ensureVisible(find.text('重试'));
      await t.pumpAndSettle();
      await tap(t, find.text('重试'));
      expect(core.last('catalog')['page'], 1);
      expect(find.text('第 4 批 推荐 0'), findsOneWidget);
      expect(find.text('第 3 批 推荐 0'), findsNothing);
      expect(find.text('续页暂时失败'), findsNothing);
      expect(
        core.calls
            .where((c) => c['action'] == 'catalog' && c['source'] == 'hongguo')
            .map((c) => c['page']),
        [1, 1, 1, 1, 1],
      );
    },
  );

  testWidgets('history asks for a cover even when an old record has no URL', (
    t,
  ) async {
    final core = FakeCore();
    final saved = {...drama}..remove('cover');
    core.records.add({
      'kind': 'progress',
      'key': 'hongguo:1:b',
      'value': {
        'drama': saved,
        'chapterId': 'hongguo:1:b',
        'index': 1,
        'positionMs': 91000,
      },
    });
    await enter(t, core);
    await tap(t, find.text('片库'));
    expect(find.text('第 1 集 · 01:31'), findsOneWidget);
    final requests = core.calls.where(
      (call) => call['action'] == 'cover' && call['refreshHistory'] == true,
    );
    expect(requests, isNotEmpty);
    expect(requests.first['drama'], saved);
  });

  testWidgets(
    'detail resumes by chapter ID, favorite and follow update persist',
    (t) async {
      final core = FakeCore();
      core.records.add({
        'kind': 'progress',
        'key': 'a',
        'value': {
          'drama': drama,
          'chapterId': 'a',
          'index': 1,
          'positionMs': 91000,
        },
      });
      await enter(t, core);
      await tap(t, find.text('远山'));
      expect(find.text('续播第 2 集 · 01:31'), findsOneWidget);
      await tap(t, find.text('收藏'));
      expect(core.last('save')['kind'], 'favorite');
      await tap(t, find.text('追剧'));
      expect(core.last('save')['kind'], 'follow');
      await t.pageBack();
      await t.pumpAndSettle();
      await tap(t, find.text('片库'));
      await tap(t, find.text('追剧'));
      await tap(t, find.text('检查更新'));
      expect(core.last('followCheck')['force'], true);
      await tap(t, find.text('更新至 5 集 · 标为已读'));
      expect(core.last('save')['value']['drama']['episodes'], 5);
    },
  );
  testWidgets(
    'module store preview confirms hosts and installs the prepared token',
    (t) async {
      final core = FakeCore();
      await enter(t, core);
      await tap(t, find.text('我的'));
      await tap(t, find.text('站源管理'));
      expect(core.last('moduleStore')['action'], 'moduleStore');
      await tap(t, find.text('从商店安装或更新'));
      await tap(t, find.text('云端模块'));
      expect(find.textContaining('api.example.org'), findsOneWidget);
      expect(core.calls.any((c) => c['action'] == 'installModule'), false);
      expect(core.last('prepareModule'), {
        'action': 'prepareModule',
        'source': 'studio',
        'repo': 'official',
      });
      await tap(t, find.text('信任并安装'));
      expect(core.last('installModule'), {
        'action': 'installModule',
        'token': 'approved-studio',
      });
      expect(find.text('添加 MacCMS'), findsOneWidget);
      expect(find.text('导入 ZIP'), findsOneWidget);
    },
  );
  testWidgets('batch reports timeouts and processes remaining modules', (
    t,
  ) async {
    final core = FakeCore();
    core.adultConfigured = true;
    core.adultUnlocked = true;
    final same = {
      'id': 'same',
      'name': '保留站',
      'version': '1.0.0',
      'adult': false,
      'origin': 'official',
      'repositoryId': 'official',
    };
    final old = {
      'id': 'upgrade',
      'name': '更新站',
      'version': '1.0.10',
      'adult': false,
      'origin': 'official',
      'repositoryId': 'official',
    };
    core.repositories.add({
      'id': 'official-adult',
      'name': '限制级仓库',
      'enabled': true,
      'official': true,
    });
    core.installed.addAll([
      {...same, 'enabled': false},
      {...old, 'version': '1.0.9', 'enabled': true},
    ]);
    core.storeItems
      ..clear()
      ..addAll([
        {...same, 'installed': true, 'installedVersion': '1.0.0'},
        {
          'id': 'broken',
          'name': '故障站',
          'version': '1.0.0',
          'adult': false,
          'origin': 'official',
          'repositoryId': 'official',
        },
        {
          ...old,
          'installed': true,
          'installedVersion': '1.0.9',
          'updateAvailable': true,
        },
        {
          'id': 'new',
          'name': '新站',
          'version': '1.0.0',
          'adult': true,
          'origin': 'official',
          'repositoryId': 'official-adult',
        },
      ]);
    await enter(t, core);
    await tap(t, find.text('我的'));
    await tap(t, find.text('站源管理'));
    await tap(t, find.text('批量安装、更新或启用站源'));
    expect(find.text('安装 2 个，更新 1 个，启用已安装站源 1 个，跳过 0 个。'), findsOneWidget);
    expect(find.text('限制级仓库'), findsOneWidget);
    await tap(t, find.text('取消'));
    expect(core.calls.where((c) => c['action'] == 'prepareModule'), isEmpty);
    await tap(t, find.text('批量安装、更新或启用站源'));
    await tap(t, find.text('确认批量处理'));
    expect(find.text('部分站源处理失败'), findsOneWidget);
    expect(find.textContaining('故障站：下载超时'), findsOneWidget);
    expect(find.text('安装 1 个，更新 1 个，启用 1 个，跳过 0 个，失败 1 个。'), findsOneWidget);
    expect(core.calls.where((c) => c['action'] == 'prepareModule'), [
      {'action': 'prepareModule', 'source': 'broken', 'repo': 'official'},
      {'action': 'prepareModule', 'source': 'upgrade', 'repo': 'official'},
      {'action': 'prepareModule', 'source': 'new', 'repo': 'official-adult'},
    ]);
    expect(core.last('enableModule'), {
      'action': 'enableModule',
      'source': 'same',
      'repositoryId': 'official',
      'version': '1.0.0',
      'adult': false,
    });
    expect(core.calls.where((c) => c['action'] == 'installModule'), [
      {'action': 'installModule', 'token': 'approved-upgrade'},
      {'action': 'installModule', 'token': 'approved-new'},
    ]);
    await tap(t, find.text('重试失败项'));
    expect(find.text('故障站 1.0.0'), findsOneWidget);
    expect(find.text('新站 1.0.0'), findsNothing);
    await tap(t, find.text('取消'));
    expect(find.text('保留站'), findsOneWidget);
    expect(find.text('upgrade · 1.0.10'), findsOneWidget);
  });
  testWidgets(
    'non-admin has no source manager and missing chapter never resumes by stale index',
    (t) async {
      final core = FakeCore()..admin = false;
      core.records.add({
        'kind': 'progress',
        'key': 'removed',
        'value': {
          'drama': drama,
          'chapterId': 'removed',
          'index': 1,
          'positionMs': 91000,
        },
      });
      await enter(t, core);
      await tap(t, find.text('远山'));
      expect(find.text('播放第 1 集'), findsOneWidget);
      expect(find.textContaining('已不在列表中'), findsOneWidget);
      await t.pageBack();
      await t.pumpAndSettle();
      await tap(t, find.text('我的'));
      expect(find.text('站源管理'), findsNothing);
    },
  );
  testWidgets('module toggle shows disabled state and custom origin badge', (
    t,
  ) async {
    final core = FakeCore();
    core.storeItems
      ..clear()
      ..add({
        'id': 'studio',
        'name': '云端模块',
        'version': '1',
        'adult': false,
        'origin': 'custom',
        'repositoryId': 'repo-1',
        'repositoryName': '我的仓库',
        'installed': true,
        'installedVersion': '1',
      });
    core.installed.add({
      'id': 'studio',
      'name': '云端模块',
      'version': '1',
      'enabled': true,
      'origin': 'custom',
      'repositoryName': '我的仓库',
    });
    await enter(t, core);
    await tap(t, find.text('我的'));
    await tap(t, find.text('站源管理'));
    expect(find.text('我的仓库'), findsOneWidget);
    expect(find.byType(Switch), findsOneWidget);
    await tap(t, find.byType(Switch));
    expect(core.last('disableModule'), {
      'action': 'disableModule',
      'source': 'studio',
    });
    expect(find.text('已停用'), findsOneWidget);
    await tap(t, find.byType(Switch));
    expect(core.last('enableModule'), {
      'action': 'enableModule',
      'source': 'studio',
    });
    expect(find.text('已停用'), findsNothing);
  });
  testWidgets('repository panel validates, toggles, adds and removes repos', (
    t,
  ) async {
    final core = FakeCore();
    await enter(t, core);
    await tap(t, find.text('我的'));
    await tap(t, find.text('站源管理'));
    await tap(t, find.text('我的站源仓库'));
    expect(find.text('官方站源仓库'), findsOneWidget);
    await tap(t, find.byType(Switch).first);
    expect(core.last('setModuleRepositoryEnabled'), {
      'action': 'setModuleRepositoryEnabled',
      'source': 'official',
      'enabled': false,
    });
    await tap(t, find.text('添加仓库'));
    await tap(t, find.text('添加'));
    expect(find.text('请填写仓库名称'), findsOneWidget);
    await t.enterText(find.byType(TextField).at(0), '失败仓库');
    await t.enterText(
      find.byType(TextField).at(1),
      'ftp://example.org/index.json',
    );
    await tap(t, find.text('添加'));
    expect(find.text('请填写以 http:// 或 https:// 开头的索引地址'), findsOneWidget);
    await t.enterText(
      find.byType(TextField).at(1),
      'https://example.org/index.json',
    );
    await tap(t, find.text('添加'));
    expect(find.text('同名或同地址的仓库已存在'), findsOneWidget);
    await t.enterText(find.byType(TextField).at(0), '我的仓库');
    await tap(t, find.text('添加'));
    expect(find.text('我的仓库'), findsOneWidget);
    expect(
      core.last('addModuleRepository')['url'],
      'https://example.org/index.json',
    );
    await tap(t, find.byTooltip('删除 我的仓库'));
    await tap(t, find.text('删除'));
    expect(find.text('我的仓库'), findsNothing);
    expect(core.repositories.length, 1);
  });
  test('initialize passes the build-time family flag', () async {
    final personal = RecordingCore(family: false);
    await personal.init(directory: Directory.systemTemp);
    expect(personal.captured, {
      'action': 'initialize',
      'root': Directory.systemTemp.absolute.path,
      'family': false,
    });
    final family = RecordingCore(family: true);
    await family.init(directory: Directory.systemTemp);
    expect(family.captured['family'], true);
    expect(playletFamily, isA<bool>());
  });
  testWidgets('personal admin adds and removes MacCMS by id', (t) async {
    final core = FakeCore();
    await enter(t, core);
    await tap(t, find.text('我的'));
    await tap(t, find.text('站源管理'));
    await tap(t, find.text('添加 MacCMS'));
    const endpoint = 'https://example.org/api.php/provide/vod/';
    await t.enterText(find.byType(TextField).at(0), '新站');
    await t.enterText(find.byType(TextField).at(1), endpoint);
    await tap(t, find.text('添加'));
    expect(core.last('addSource'), {
      'action': 'addSource',
      'name': '新站',
      'endpoint': endpoint,
    });
    expect(find.text('新站'), findsOneWidget);
    await tap(t, find.byTooltip('移除 新站'));
    await tap(t, find.text('移除'));
    expect(core.last('removeSource'), {
      'action': 'removeSource',
      'id': 'mac-1',
    });
    expect(find.text('新站'), findsNothing);
  });
  testWidgets('family label is visible before login too', (t) async {
    final core = FakeCore()..familyMode = true;
    await t.binding.setSurfaceSize(const Size(390, 844));
    addTearDown(() => t.binding.setSurfaceSize(null));
    await t.pumpWidget(MainApp(bridge: core));
    await t.pumpAndSettle();
    expect(find.text('家庭版'), findsOneWidget);
  });
  testWidgets('family channel hides adult and custom repository controls', (
    t,
  ) async {
    final core = FakeCore()..familyMode = true;
    core.storeItems.add({
      'id': 'adult-one',
      'name': '成人站',
      'version': '1',
      'adult': true,
      'origin': 'official',
      'repositoryId': 'official-adult',
      'repositoryName': '官方成人仓库',
    });
    core.installed.add({
      'id': 'adult-one',
      'name': '成人站',
      'version': '1',
      'adult': true,
      'enabled': true,
    });
    await enter(t, core);
    await tap(t, find.text('我的'));
    expect(find.textContaining('家庭版'), findsWidgets);
    expect(find.textContaining('限制级'), findsNothing);
    expect(find.text('设置 PIN'), findsNothing);
    expect(find.text('解锁'), findsNothing);
    await tap(t, find.text('站源管理'));
    expect(find.text('站源管理 · 家庭版'), findsOneWidget);
    expect(find.text('我的站源仓库'), findsNothing);
    expect(find.text('导入 ZIP'), findsNothing);
    expect(find.text('添加 MacCMS'), findsNothing);
    expect(find.text('成人站'), findsNothing);
    await tap(t, find.byTooltip('刷新'));
    expect(core.last('refreshCatalog'), {'action': 'refreshCatalog'});
    expect(
      core.calls.any(
        (c) =>
            c['action'] == 'moduleIndex' ||
            c['action'] == 'moduleRepositories' ||
            c['action'] == 'adultStatus' ||
            c['action'] == 'customSources' ||
            c['action'] == 'addSource',
      ),
      false,
    );
    await t.pageBack();
    await t.pumpAndSettle();
    await tap(t, find.text('网络代理'));
    expect(find.text('添加代理'), findsOneWidget);
  });
  testWidgets('adult PIN setup, unlock, lock and store visibility', (t) async {
    final core = FakeCore();
    core.storeItems.add({
      'id': 'adult-one',
      'name': '成人站',
      'version': '1',
      'adult': true,
      'origin': 'official',
      'repositoryId': 'official-adult',
      'repositoryName': '官方成人仓库',
    });
    await enter(t, core);
    await tap(t, find.text('我的'));
    await revealSetting(t, '个人版 · 未设置 PIN');
    expect(find.text('个人版 · 未设置 PIN'), findsOneWidget);
    await tap(t, find.text('站源管理'));
    await tap(t, find.text('从商店安装或更新'));
    expect(find.text('成人站'), findsNothing);
    Navigator.of(t.element(find.text('选择模块商店条目'))).pop();
    await t.pumpAndSettle();
    await t.pageBack();
    await t.pumpAndSettle();
    await tap(t, find.text('设置 PIN'));
    await t.enterText(find.byType(TextField), '2468');
    await tap(t, find.text('保存 PIN'));
    expect(find.text('请先确认已满 18 周岁'), findsOneWidget);
    await tap(t, find.text('我已满 18 周岁'));
    await tap(t, find.text('保存 PIN'));
    expect(core.last('adultSetup'), {
      'action': 'adultSetup',
      'pin': '2468',
      'confirm18': true,
    });
    expect(find.text('个人版 · 已解锁'), findsOneWidget);
    await tap(t, find.text('站源管理'));
    await tap(t, find.text('从商店安装或更新'));
    expect(find.text('成人站'), findsOneWidget);
    expect(find.text('限制级'), findsOneWidget);
    Navigator.of(t.element(find.text('成人站'))).pop();
    await t.pumpAndSettle();
    await t.pageBack();
    await t.pumpAndSettle();
    await tap(t, find.text('锁定'));
    expect(core.last('adultLock'), {'action': 'adultLock'});
    expect(find.text('个人版 · 已锁定'), findsOneWidget);
    await tap(t, find.text('解锁'));
    expect(find.text('解锁限制级站源'), findsOneWidget);
    await t.enterText(
      find.descendant(
        of: find.byType(AlertDialog),
        matching: find.byType(TextField),
      ),
      '2468',
    );
    await tap(t, find.text('我已满 18 周岁'));
    await tap(
      t,
      find.descendant(of: find.byType(AlertDialog), matching: find.text('解锁')),
    );
    expect(core.last('adultUnlock'), {
      'action': 'adultUnlock',
      'pin': '2468',
      'confirm18': true,
    });
    expect(find.text('个人版 · 已解锁'), findsOneWidget);
    final lockCalls = core.calls.where((c) => c['action'] == 'adultLock');
    for (final state in [
      AppLifecycleState.inactive,
      AppLifecycleState.hidden,
      AppLifecycleState.paused,
    ]) {
      t.binding.handleAppLifecycleStateChanged(state);
    }
    await t.pump();
    expect(core.calls.where((c) => c['action'] == 'adultLock'), lockCalls);
    expect(find.text('个人版 · 已解锁'), findsOneWidget);
    for (final state in [
      AppLifecycleState.hidden,
      AppLifecycleState.inactive,
      AppLifecycleState.resumed,
    ]) {
      t.binding.handleAppLifecycleStateChanged(state);
    }
  });
  testWidgets('proxy profiles save, test, route, edit and delete', (t) async {
    final core = FakeCore();
    await enter(t, core);
    await tap(t, find.text('我的'));
    await revealSetting(t, '网络代理');
    await tap(t, find.text('网络代理'));
    expect(core.last('proxyState')['action'], 'proxyState');
    expect(find.text('尚未添加代理配置，默认直连。'), findsOneWidget);
    await tap(t, find.text('添加代理'));
    await t.enterText(find.byType(TextField).at(0), '家代理');
    await t.enterText(find.byType(TextField).at(1), '127.0.0.1');
    await t.enterText(find.byType(TextField).at(2), '7890');
    await t.enterText(find.byType(TextField).at(3), 'user');
    await t.enterText(find.byType(TextField).at(4), 'secret');
    await tap(t, find.text('保存'));
    expect(core.last('saveProxy'), {
      'action': 'saveProxy',
      'name': '家代理',
      'protocol': 'http',
      'host': '127.0.0.1',
      'port': 7890,
      'username': 'user',
      'password': 'secret',
    });
    expect(find.text('家代理'), findsOneWidget);
    expect(find.text('http://127.0.0.1:7890'), findsOneWidget);
    expect(find.textContaining('已保存认证'), findsOneWidget);
    await tap(t, find.byTooltip('测试 家代理'));
    expect(core.last('testProxy'), {'action': 'testProxy', 'id': 'p1'});
    expect(find.textContaining('测试成功'), findsOneWidget);
    expect(find.textContaining('42 ms'), findsOneWidget);
    expect(find.textContaining('203.0.113.9'), findsOneWidget);
    await tap(t, find.byTooltip('设为默认 家代理'));
    expect(core.last('setDefaultProxy'), {
      'action': 'setDefaultProxy',
      'id': 'p1',
    });
    expect(find.text('当前默认：家代理'), findsOneWidget);
    expect(find.text('默认'), findsOneWidget);
    await tap(t, find.byType(DropdownButton<String>).at(0));
    await tap(t, find.text('直连').last);
    expect(core.last('setDefaultProxy'), {
      'action': 'setDefaultProxy',
      'id': '',
    });
    await tap(t, find.byType(DropdownButton<String>).at(1));
    await tap(t, find.text('代理：家代理').last);
    expect(core.last('setSourceProxy'), {
      'action': 'setSourceProxy',
      'source': 'hongguo',
      'route': 'profile:p1',
    });
    await tap(t, find.byTooltip('编辑 家代理'));
    await t.enterText(find.byType(TextField).at(1), 'bad.example');
    await tap(t, find.text('保存'));
    expect(core.last('saveProxy')['id'], 'p1');
    expect(core.last('saveProxy').containsKey('password'), false);
    await tap(t, find.byTooltip('测试 家代理'));
    expect(find.textContaining('测试失败'), findsOneWidget);
    expect(find.textContaining('代理连接被拒绝'), findsOneWidget);
    await tap(t, find.byTooltip('删除 家代理'));
    await tap(t, find.text('删除'));
    expect(core.last('deleteProxy'), {'action': 'deleteProxy', 'id': 'p1'});
    expect(find.text('家代理'), findsNothing);
    expect(find.text('尚未添加代理配置，默认直连。'), findsOneWidget);
  });
}
