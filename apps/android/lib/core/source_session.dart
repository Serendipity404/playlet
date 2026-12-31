import 'package:flutter/services.dart';

import 'core.dart';

/// Platform WebView verification bridge plus core session persistence for
/// sources that cannot be fetched without an interactive human check.
class SourceSessionVerifier {
  SourceSessionVerifier._();
  static const _channel = MethodChannel('app.playlet/source_verify');

  static bool needsVerification(String source) => source == 'supjav';

  static String? verifyUrl(String source) =>
      source == 'supjav' ? 'https://supjav.com/zh/' : null;

  static bool isChallenge(Object error) =>
      error is CoreError && error.code == 'challenge_required';

  static Future<Json> verifyInWebView(Core core, String source) async {
    final url = verifyUrl(source);
    if (url == null) throw CoreError('该站源不需要官网验证', 'unsupported');
    Map<String, String>? result;
    try {
      result = await _channel.invokeMapMethod<String, String>('open', {
        'url': url,
      });
    } on PlatformException catch (error) {
      if (error.code == 'cancelled') {
        throw CoreError('已取消官网验证', 'cancelled');
      }
      if (error.code == 'no_cookie') {
        throw CoreError('尚未取得验证 Cookie，请完成人机验证后重试', 'challenge_required');
      }
      throw CoreError(error.message ?? '无法打开官网验证页', error.code);
    } on MissingPluginException {
      throw CoreError('当前平台不支持应用内官网验证', 'unsupported');
    }
    final cookie = result?['cookie'] ?? '';
    if (cookie.isEmpty) {
      throw CoreError('尚未取得验证 Cookie，请完成人机验证后重试', 'challenge_required');
    }
    return save(
      core,
      source,
      cookie: cookie,
      userAgent: result?['userAgent'] ?? '',
    );
  }

  static Future<Json> save(
    Core core,
    String source, {
    required String cookie,
    String userAgent = '',
    int expiresAt = 0,
  }) async {
    final status = await core.call('sourceSessionSave', {
      'source': source,
      'cookie': cookie,
      'userAgent': userAgent,
      'expiresAt': expiresAt,
    }) as Json;
    if (status['verified'] != true) {
      throw CoreError('验证会话未保存，请重新完成验证', 'challenge_required');
    }
    return status;
  }

  static Future<Json> status(Core core, String source) async {
    return await core.call('sourceSessionStatus', {'source': source}) as Json;
  }

  static Future<void> clear(Core core, String source) async {
    await core.call('sourceSessionClear', {'source': source});
  }
}
