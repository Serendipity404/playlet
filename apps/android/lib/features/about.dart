import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

import '../core/core.dart';
import 'brand.dart';

class AppRelease extends ChangeNotifier {
  AppRelease(this.core);
  final Core core;
  static const project = 'https://github.com/Serendipity404/playlet';
  static const _platform = MethodChannel('app.playlet/about');
  bool _disposed = false;
  bool _dismissed = false;
  bool busy = false;
  String version = '';
  String error = '';
  Json? latest;

  bool get showNotice => !_dismissed && latest?['available'] == true;

  void dismiss() {
    _dismissed = true;
    notifyListeners();
  }

  Future<void> check({bool manual = false}) async {
    if (_disposed || busy) return;
    busy = true;
    error = '';
    notifyListeners();
    try {
      if (version.isEmpty) {
        version = await _platform.invokeMethod<String>('version') ?? '';
      }
      if (_disposed) return;
      if (version.isEmpty) throw CoreError('当前安装版本无法读取', 'version');
      final result = await core.call('checkUpdate', {
        'version': version,
        'manual': manual,
      }) as Json;
      if (_disposed) return;
      if (latest?['version'] != result['version']) _dismissed = false;
      latest = result;
    } catch (cause) {
      if (_disposed) return;
      error = cause is CoreError ? cause.message : '暂时无法检查版本，请稍后重试';
    } finally {
      if (!_disposed) {
        busy = false;
        notifyListeners();
      }
    }
  }

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }
}

class AboutPlaylet extends StatelessWidget {
  const AboutPlaylet(this.release, {super.key});
  final AppRelease release;

  Future<void> _open(BuildContext context, String? value) async {
    if (value == null) return;
    final url = Uri.tryParse(value);
    if (url == null ||
        url.scheme != 'https' ||
        url.host != 'github.com' ||
        !(url.path == '/Serendipity404/playlet' ||
            url.path.startsWith('/Serendipity404/playlet/'))) {
      return;
    }
    try {
      if (await launchUrl(url, mode: LaunchMode.externalApplication)) return;
    } catch (_) {
      // The device may have no active system browser.
    }
    if (context.mounted) feedbackMessage(context, '无法打开系统浏览器');
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('关于 Playlet')),
    body: SafeArea(
      child: ListenableBuilder(
        listenable: release,
        builder: (context, _) {
          final latest = release.latest;
          final asset = latest?['assetUrl'] as String?;
          return ListView(
            padding: const EdgeInsets.all(16),
            children: [
              const SectionHeading('Playlet'),
              ListTile(
                title: const Text('当前版本'),
                subtitle: Text(release.core.family ? '家庭版' : '个人版'),
                trailing: Text(release.version.isEmpty ? '—' : release.version),
              ),
              const ListTile(
                title: Text('维护者'),
                subtitle: Text('Serendipity404'),
              ),
              ListTile(
                title: const Text('开源项目 · MIT 许可'),
                trailing: const Icon(Icons.open_in_new),
                onTap: () => _open(context, AppRelease.project),
              ),
              ListTile(
                title: const Text('问题反馈'),
                trailing: const Icon(Icons.open_in_new),
                onTap: () => _open(context, '${AppRelease.project}/issues'),
              ),
              const SectionHeading('软件更新'),
              ListTile(
                title: const Text('检查更新'),
                subtitle: Text(
                  release.busy
                      ? '正在检查 GitHub Releases…'
                      : release.error.isNotEmpty
                      ? release.error
                      : latest?['available'] == true
                      ? '发现新版本 ${latest!['version']}'
                      : latest != null
                      ? '当前已是最新版本'
                      : '检查最新正式版',
                ),
                trailing: const Icon(Icons.refresh),
                onTap: release.busy ? null : () => release.check(manual: true),
              ),
              if (latest?['available'] == true)
                ListTile(
                  title: Text(asset == null ? '查看 GitHub 发布说明' : '打开手机安装包下载页'),
                  subtitle: asset == null
                      ? const Text('此发布未提供匹配当前设备和版本通道的安装包')
                      : null,
                  trailing: const Icon(Icons.open_in_new),
                  onTap: () =>
                      _open(context, asset ?? latest!['releaseUrl'] as String?),
                ),
              const SectionHeading('使用声明'),
              const Padding(
                padding: EdgeInsets.all(12),
                child: Text(
                  'Playlet 提供本地片库与播放工具。第三方站源的内容、可用性及使用条款由各站源提供。请仅访问您有权使用的内容，并遵守当地法律与站源条款。',
                ),
              ),
            ],
          );
        },
      ),
    ),
  );
}
