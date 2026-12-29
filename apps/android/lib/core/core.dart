import 'dart:convert';
import 'dart:ffi';
import 'dart:io';
import 'dart:isolate';

import 'package:ffi/ffi.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:path_provider/path_provider.dart';

typedef Json = Map<String, dynamic>;
typedef _NativeRequest = Pointer<Utf8> Function(Pointer<Utf8>);
const playletFamily =
    String.fromEnvironment('CHANNEL', defaultValue: 'personal') == 'family';

class CoreError implements Exception {
  final String message;
  final String? code;
  CoreError(this.message, this.code);
  @override
  String toString() => message;
}

// Resolve the library inside the isolate. No pointer crosses isolate boundaries.
Json _invoke(String path, String request) {
  final lib = DynamicLibrary.open(path);
  final send = lib.lookupFunction<_NativeRequest, _NativeRequest>(
    'PlayletRequest',
  );
  final release = lib
      .lookupFunction<
        Void Function(Pointer<Utf8>),
        void Function(Pointer<Utf8>)
      >('PlayletFree');
  final input = request.toNativeUtf8();
  Pointer<Utf8> output = nullptr;
  try {
    output = send(input);
    if (output == nullptr) throw StateError('核心未返回数据');
    return jsonDecode(output.toDartString()) as Json;
  } finally {
    malloc.free(input);
    if (output != nullptr) release(output);
    // Keep the Go runtime resident. DynamicLibrary.open reuses its handle.
  }
}

class Core {
  Core({this.library = 'libplaylet.so', this.family = playletFamily});
  final String library;
  bool family;
  String session = '';
  static const _credentials = FlutterSecureStorage(
    aOptions: AndroidOptions(resetOnError: false),
  );
  String get _credentialKey => 'login.${family ? 'family' : 'personal'}';

  Future<Json> init({Directory? directory}) async {
    final root = directory ?? await getApplicationSupportDirectory();
    final data = await call('initialize', {
      'root': root.absolute.path,
      'family': family,
    }) as Json;
    family = family || data['channel'] == 'family';
    return data;
  }

  Future<dynamic> call(String action, [Json params = const {}]) async {
    final input = jsonEncode({...params, 'action': action, 'session': session});
    final path = library;
    final envelope = await Isolate.run(() => _invoke(path, input));
    if (envelope['ok'] != true) {
      throw CoreError(envelope['error'] ?? '请求失败', envelope['code']);
    }
    return envelope['data'];
  }

  Future<Json?> restoreSession() async {
    final String? credential;
    try {
      credential = await _credentials.read(key: _credentialKey);
    } catch (_) {
      throw CoreError('无法读取系统凭证库，请解锁后重试。', 'credential_storage');
    }
    if (credential == null) return null;
    try {
      return await call('restoreSession', {'credential': credential}) as Json;
    } on CoreError catch (error) {
      if (error.code != 'session_invalid') rethrow;
      try {
        await clearRecoveryCredential();
      } catch (_) {
        // The core has invalidated it. Retry cleanup when storage is available.
      }
      return null;
    }
  }

  Future<void> saveRecoveryCredential(String credential) =>
      _credentials.write(key: _credentialKey, value: credential);

  Future<void> clearRecoveryCredential() =>
      _credentials.delete(key: _credentialKey);

  Future<void> cancelRead(String readId) async {
    await call('cancelRead', {'readId': readId});
  }
}

final core = Core();
