import 'package:flutter/material.dart';

import 'core/core.dart';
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
  late Future<Json> startup = widget.bridge.init();
  Library? library;

  Future<void> authenticate(bool register, String name, String password) async {
    final bridge = widget.bridge;
    final data = await bridge.call(register ? 'register' : 'login', {
      'name': name,
      'password': password,
    });
    bridge.session = data['session'];
    final next = Library(bridge, data['user']);
    try {
      await next.load();
    } catch (_) {
      next.dispose();
      try {
        await bridge.call('logout');
      } finally {
        bridge.session = '';
      }
      rethrow;
    }
    if (!mounted) {
      next.dispose();
      return;
    }
    setState(() => library = next);
  }

  Future<void> logout() async {
    await widget.bridge.call('logout');
    widget.bridge.session = '';
    if (!mounted) return;
    final old = library;
    setState(() {
      library = null;
      startup = Future.value({'hasUsers': true});
    });
    old?.dispose();
  }

  @override
  void dispose() {
    library?.dispose();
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
        theme: cinema(active?.light ?? false),
        home: active == null
            ? FutureBuilder<Json>(
                future: startup,
                builder: (context, snapshot) {
                  if (snapshot.hasData) {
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
                          child: snapshot.hasError
                              ? Notice(
                                  snapshot.error!,
                                  retry: () => setState(
                                    () => startup = widget.bridge.init(),
                                  ),
                                )
                              : const CircularProgressIndicator(),
                        ),
                      ),
                    ),
                  );
                },
              )
            : _Home(active, logout, widget.settingsExtras),
      );
    },
  );
}

class _Home extends StatefulWidget {
  const _Home(this.library, this.logout, this.extras);
  final Library library;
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
        Settings(widget.library, widget.logout, widget.extras),
      ],
    ),
    bottomNavigationBar: NavigationBar(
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
