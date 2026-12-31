import 'package:flutter/material.dart';

import '../core/core.dart';
import '../core/source_session.dart';

const defaultVerifyUserAgent =
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

/// Opens the source verification dialog; resolves true after a session is
/// saved so callers can retry the failed operation.
Future<bool> showSourceVerificationDialog(
  BuildContext context,
  Core core,
  String source,
) async {
  if (!SourceSessionVerifier.needsVerification(source)) return false;
  final saved = await showDialog<bool>(
    context: context,
    barrierDismissible: false,
    builder: (context) => _SourceVerificationDialog(core: core, source: source),
  );
  return saved == true;
}

class _SourceVerificationDialog extends StatefulWidget {
  const _SourceVerificationDialog({required this.core, required this.source});
  final Core core;
  final String source;

  @override
  State<_SourceVerificationDialog> createState() =>
      _SourceVerificationDialogState();
}

class _SourceVerificationDialogState extends State<_SourceVerificationDialog> {
  final _cookie = TextEditingController();
  final _userAgent = TextEditingController(text: defaultVerifyUserAgent);
  bool _busy = false;
  bool _verified = false;
  bool _manual = false;
  String _message = '';
  String _error = '';

  @override
  void initState() {
    super.initState();
    _loadStatus();
  }

  @override
  void dispose() {
    _cookie.dispose();
    _userAgent.dispose();
    super.dispose();
  }

  Future<void> _loadStatus() async {
    try {
      final status = await SourceSessionVerifier.status(
        widget.core,
        widget.source,
      );
      if (mounted) setState(() => _verified = status['verified'] == true);
    } catch (_) {
      // Status is advisory; opening the verification page still works.
    }
  }

  Future<void> _run(Future<void> Function() action) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _error = '';
      _message = '';
    });
    try {
      await action();
    } on CoreError catch (error) {
      if (mounted) setState(() => _error = error.message);
    } catch (error) {
      if (mounted) setState(() => _error = '$error');
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openWebView() => _run(() async {
    await SourceSessionVerifier.verifyInWebView(widget.core, widget.source);
    if (mounted) Navigator.pop(context, true);
  });

  Future<void> _saveManual() => _run(() async {
    final cookie = _cookie.text.trim();
    if (cookie.isEmpty) {
      setState(() => _error = '请粘贴从官网浏览器复制的 Cookie');
      return;
    }
    await SourceSessionVerifier.save(
      widget.core,
      widget.source,
      cookie: cookie,
      userAgent: _userAgent.text.trim(),
    );
    if (mounted) Navigator.pop(context, true);
  });

  Future<void> _clear() => _run(() async {
    await SourceSessionVerifier.clear(widget.core, widget.source);
    if (!mounted) return;
    setState(() {
      _verified = false;
      _message = '已清除保存的验证会话';
    });
  });

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    return AlertDialog(
      scrollable: true,
      title: const Text('SupJav 官网验证'),
      content: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Icon(
                _verified ? Icons.verified_user : Icons.gpp_maybe_outlined,
                color: _verified ? colors.primary : colors.error,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Text(
                  _verified ? '已保存验证会话' : '未验证或验证已过期',
                  style: const TextStyle(fontWeight: FontWeight.w600),
                ),
              ),
            ],
          ),
          const SizedBox(height: 10),
          const Text(
            'SupJav 官网要求完成 Cloudflare 人机验证。请在应用内打开的官网页面完成验证，'
            '在官网看到视频列表后，点页面上的“我已完成验证”。Cookie 只保存在本机，不会上传或同步。',
          ),
          const SizedBox(height: 8),
          const Text(
            '如果应用内验证页无法通过，可在浏览器登录后手动粘贴 Cookie 与 User-Agent。',
            style: TextStyle(fontSize: 12),
          ),
          if (_message.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(_message, style: TextStyle(color: colors.primary)),
          ],
          if (_error.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(_error, style: TextStyle(color: colors.error)),
          ],
          const SizedBox(height: 12),
          FilledButton.icon(
            onPressed: _busy ? null : _openWebView,
            icon: const Icon(Icons.open_in_browser),
            label: const Text('打开 SupJav 官网验证'),
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 8,
            children: [
              TextButton(
                onPressed: _busy
                    ? null
                    : () => setState(() => _manual = !_manual),
                child: Text(_manual ? '收起手动填写' : '手动填写 Cookie'),
              ),
              TextButton(
                onPressed: _busy || !_verified ? null : _clear,
                child: const Text('清除已保存会话'),
              ),
            ],
          ),
          if (_manual) ...[
            const SizedBox(height: 6),
            TextField(
              controller: _cookie,
              enabled: !_busy,
              minLines: 2,
              maxLines: 5,
              decoration: const InputDecoration(
                labelText: 'Cookie',
                hintText: 'cf_clearance=...; ...',
                border: OutlineInputBorder(),
              ),
            ),
            const SizedBox(height: 8),
            TextField(
              controller: _userAgent,
              enabled: !_busy,
              maxLines: 2,
              decoration: const InputDecoration(
                labelText: 'User-Agent（需与获取 Cookie 的浏览器一致）',
                border: OutlineInputBorder(),
              ),
            ),
            const SizedBox(height: 8),
            OutlinedButton.icon(
              onPressed: _busy ? null : _saveManual,
              icon: const Icon(Icons.save_outlined),
              label: const Text('保存手动填写的会话'),
            ),
          ],
        ],
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.pop(context, false),
          child: const Text('关闭'),
        ),
        if (_busy)
          const Padding(
            padding: EdgeInsets.symmetric(horizontal: 12),
            child: SizedBox(
              width: 20,
              height: 20,
              child: CircularProgressIndicator(strokeWidth: 2),
            ),
          ),
      ],
    );
  }
}
