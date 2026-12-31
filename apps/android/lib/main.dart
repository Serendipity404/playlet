import 'dart:async';

import 'package:flutter/material.dart';

import 'core/core.dart';
import 'features/about.dart';
import 'features/brand.dart';
import 'features/discover.dart';
import 'features/library.dart';
import 'features/shelf.dart';
import 'features/settings.dart';

void main() => runApp(MainApp(bridge: core));

class MainApp extends StatefulWidget {
  const MainApp({super.key, required this.bridge, this.settingsExtras});
  final Core bridge;
  final Widget Function(Library)? settingsExtras;
  @override
  State<MainApp> createState() => _MainAppState();
}

class _MainAppState extends State<MainApp> {
  late Future<Json> startup = start();
  late final release = AppRelease(widget.bridge);
  bool checkedRelease = false;
  Json? initialized, pendingUser;
  Library? library;
  bool loggingOut = false;
  final messenger = GlobalKey<ScaffoldMessengerState>();

  Future<Json> start() async {
    final bridge = widget.bridge;
    final info = await bridge.init();
    initialized = info;
    if (mounted && !checkedRelease) {
      checkedRelease = true;
      unawaited(release.check());
    }
    if (info['hasUsers'] != true) return info;
    if (pendingUser == null) {
      final restored = await bridge.restoreSession();
      if (restored == null) return info;
      bridge.session = restored['session'];
      pendingUser = restored['user'];
    }
    return loadLibrary(info);
  }

  Future<Json> loadLibrary(Json info) async {
    final bridge = widget.bridge;
    final next = Library(bridge, pendingUser!);
    try {
      await next.load();
    } catch (error) {
      next.dispose();
      if (error is! CoreError || error.code != 'session_invalid') rethrow;
      bridge.session = '';
      pendingUser = null;
      return info;
    }
    if (!mounted) {
      next.dispose();
      return info;
    }
    setState(() {
      pendingUser = null;
      library = next;
    });
    return info;
  }

  void showNotice(String text) =>
      WidgetsBinding.instance.addPostFrameCallback((_) {
        messenger.currentState?.showSnackBar(SnackBar(content: Text(text)));
      });

  Future<void> authenticate(bool register, String name, String password) async {
    final bridge = widget.bridge;
    final data = await bridge.call(register ? 'register' : 'login', {
      'name': name,
      'password': password,
      'remember': true,
    });
    bridge.session = data['session'];
    pendingUser = data['user'];
    final info = {...?initialized, 'hasUsers': true};
    initialized = info;
    final credential = data['credential'];
    if (credential is String) {
      try {
        await bridge.saveRecoveryCredential(credential);
      } catch (_) {
        showNotice('本次已登录。系统凭证库不可用，重新打开应用时需要登录。');
      }
    }
    if (mounted) {
      final loading = loadLibrary(info);
      setState(() {
        startup = loading;
      });
    }
  }

  Future<void> logout() async {
    if (loggingOut) return;
    loggingOut = true;
    final bridge = widget.bridge;
    try {
      final result = await bridge.call('logout', {'remember': true});
      if (result is Json && result['credentialRevoked'] == true) {
        try {
          await bridge.clearRecoveryCredential();
        } catch (_) {
          showNotice('已退出登录。系统凭证库暂时不可用。');
        }
      }
    } on CoreError catch (error) {
      if (error.code != 'session_invalid') rethrow;
    } finally {
      loggingOut = false;
    }
    bridge.session = '';
    pendingUser = null;
    if (!mounted) return;
    final old = library;
    setState(() {
      library = null;
      startup = Future.value({...?initialized, 'hasUsers': true});
    });
    old?.dispose();
  }

  @override
  void dispose() {
    library?.dispose();
    release.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: Listenable.merge([library]),
    builder: (context, _) {
      final active = library;
      return MaterialApp(
        title: 'Playlet',
        debugShowCheckedModeBanner: false,
        scaffoldMessengerKey: messenger,
        theme: cinema(active?.light ?? false),
        home: active == null
            ? FutureBuilder<Json>(
                future: startup,
                builder: (context, snapshot) {
                  if (snapshot.connectionState == ConnectionState.done &&
                      snapshot.hasData) {
                    return _Account(
                      first: snapshot.data!['hasUsers'] != true,
                      authenticate: authenticate,
                      family:
                          snapshot.data!['channel'] == 'family' ||
                          widget.bridge.family,
                    );
                  }
                  return Scaffold(
                    body: SafeArea(
                      child: Center(
                        child: SingleChildScrollView(
                          child:
                              snapshot.connectionState ==
                                      ConnectionState.done &&
                                  snapshot.hasError
                              ? Column(
                                  mainAxisSize: MainAxisSize.min,
                                  children: [
                                    Notice(
                                      snapshot.error!,
                                      retry: () {
                                        final loading = start();
                                        setState(() {
                                          startup = loading;
                                        });
                                      },
                                    ),
                                    if (initialized != null &&
                                        pendingUser == null)
                                      TextButton(
                                        onPressed: () => setState(() {
                                          startup = Future.value(initialized!);
                                        }),
                                        child: const Text('使用密码登录'),
                                      ),
                                  ],
                                )
                              : const CircularProgressIndicator(),
                        ),
                      ),
                    ),
                  );
                },
              )
            : _Home(active, logout, widget.settingsExtras, release),
      );
    },
  );
}

class _Home extends StatefulWidget {
  const _Home(this.library, this.logout, this.extras, this.release);
  final Library library;
  final AppRelease release;
  final Future<void> Function() logout;
  final Widget Function(Library)? extras;
  @override
  State<_Home> createState() => _HomeState();
}

class _HomeState extends State<_Home> {
  int tab = 0;
  @override
  Widget build(BuildContext context) => Scaffold(
    body: IndexedStack(
      index: tab,
      children: [
        Discover(widget.library),
        Shelf(widget.library),
        Settings(widget.library, widget.logout, widget.extras, widget.release),
      ],
    ),
    bottomNavigationBar: ListenableBuilder(
      listenable: widget.release,
      child: _navigation(),
      builder: (context, navigation) => Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (widget.release.showNotice)
            MaterialBanner(
              content: Text('Playlet ${widget.release.latest!['version']} 已发布'),
              actions: [
                TextButton(
                  onPressed: () {
                    widget.release.dismiss();
                    Navigator.push(
                      context,
                      MaterialPageRoute(
                        builder: (_) => AboutPlaylet(widget.release),
                      ),
                    );
                  },
                  child: const Text('查看更新'),
                ),
                TextButton(
                  onPressed: widget.release.dismiss,
                  child: const Text('稍后'),
                ),
              ],
            ),
          navigation!,
        ],
      ),
    ),
  );

  Widget _navigation() => DecoratedBox(
    decoration: BoxDecoration(
      border: Border(
        top: BorderSide(color: Theme.of(context).colorScheme.outlineVariant),
      ),
    ),
    child: NavigationBar(
      selectedIndex: tab,
      onDestinationSelected: (n) => setState(() => tab = n),
      destinations: const [
        NavigationDestination(
          icon: Icon(Icons.explore_outlined),
          selectedIcon: Icon(Icons.explore),
          label: '发现',
        ),
        NavigationDestination(
          icon: Icon(Icons.video_library_outlined),
          selectedIcon: Icon(Icons.video_library),
          label: '片库',
        ),
        NavigationDestination(
          icon: Icon(Icons.person_outline_rounded),
          selectedIcon: Icon(Icons.person_rounded),
          label: '我的',
        ),
      ],
    ),
  );
}

class _Account extends StatefulWidget {
  const _Account({
    required this.first,
    required this.authenticate,
    this.family = false,
  });
  final bool first;
  final bool family;
  final Future<void> Function(bool, String, String) authenticate;
  @override
  State<_Account> createState() => _AccountState();
}

class _AccountState extends State<_Account> {
  final name = TextEditingController(), password = TextEditingController();
  late bool register = widget.first;
  bool hidden = true, busy = false;
  String? error;
  @override
  void dispose() {
    name.dispose();
    password.dispose();
    super.dispose();
  }

  Future<void> submit() async {
    if (busy) return;
    final user = name.text.trim(), secret = password.text;
    if (user.isEmpty ||
        user.runes.length > 32 ||
        secret.runes.length < 8 ||
        secret.runes.length > 128) {
      setState(() => error = '用户名需 1–32 个字符，密码需 8–128 个字符');
      return;
    }
    setState(() {
      busy = true;
      error = null;
    });
    try {
      await widget.authenticate(register, user, secret);
    } catch (e) {
      if (mounted) setState(() => error = '$e');
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    body: SafeArea(
      child: Center(
        child: SingleChildScrollView(
          padding: const EdgeInsets.all(24),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 400),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Brand(),
                const SizedBox(height: 30),
                ClipRRect(
                  borderRadius: BorderRadius.circular(12),
                  child: Image.asset(
                    'assets/cloud.jpg',
                    height: 112,
                    fit: BoxFit.cover,
                  ),
                ),
                const SizedBox(height: 24),
                Text(
                  register ? '创建本地账号' : '欢迎回来',
                  style: Theme.of(context).textTheme.headlineMedium
                      ?.copyWith(fontWeight: FontWeight.w800),
                ),
                if (widget.family) ...[
                  const SizedBox(height: 6),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Text(
                      '家庭版',
                      style: TextStyle(
                        color: Theme.of(context).colorScheme.primary,
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                  ),
                ],
                const SizedBox(height: 6),
                Text(widget.first ? '首个账号将成为本机管理员' : '片库与观看记录保存在这台设备上'),
                const SizedBox(height: 22),
                TextField(
                  controller: name,
                  enabled: !busy,
                  textInputAction: TextInputAction.next,
                  decoration: const InputDecoration(
                    labelText: '用户名',
                    prefixIcon: Icon(Icons.person_outline),
                  ),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: password,
                  enabled: !busy,
                  obscureText: hidden,
                  autocorrect: false,
                  enableSuggestions: false,
                  onSubmitted: (_) => submit(),
                  decoration: InputDecoration(
                    labelText: '密码',
                    hintText: '至少 8 个字符',
                    prefixIcon: const Icon(Icons.lock_outline),
                    suffixIcon: IconButton(
                      tooltip: hidden ? '显示密码' : '隐藏密码',
                      onPressed: () => setState(() => hidden = !hidden),
                      icon: Icon(
                        hidden
                            ? Icons.visibility_outlined
                            : Icons.visibility_off_outlined,
                      ),
                    ),
                  ),
                ),
                if (error != null)
                  Padding(
                    padding: const EdgeInsets.only(top: 12),
                    child: Text(
                      error!,
                      style: TextStyle(
                        color: Theme.of(context).colorScheme.error,
                      ),
                    ),
                  ),
                const SizedBox(height: 20),
                FilledButton(
                  onPressed: busy ? null : submit,
                  child: Text(
                    busy
                        ? '请稍候…'
                        : register
                        ? '注册并进入'
                        : '登录',
                  ),
                ),
                if (!widget.first)
                  TextButton(
                    onPressed: busy
                        ? null
                        : () => setState(() {
                            register = !register;
                            error = null;
                            password.clear();
                          }),
                    child: Text(register ? '已有账号，去登录' : '注册本地账号'),
                  ),
              ],
            ),
          ),
        ),
      ),
    ),
  );
}
