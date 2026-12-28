import 'dart:ffi';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:playlet/core/core.dart';

bool sharedCoreReady(File lib) {
  if (!Platform.isLinux || !lib.existsSync()) return false;
  try {
    return DynamicLibrary.open(lib.path).providesSymbol('PlayletRequest');
  } catch (_) {
    return false;
  }
}

void main() {
  final lib = File('../desktop/src-tauri/binaries/libplaylet.so').absolute;
  test(
    'shared core initializes, cancels and rejects privileged actions',
    () async {
      final tmp = await Directory.systemTemp.createTemp('playlet-');
      addTearDown(() => tmp.delete(recursive: true));
      final bridge = Core(library: lib.path);
      final data = await bridge.init(directory: tmp);
      expect(data, isA<Json>());
      await Future.wait(List.generate(8, (i) => bridge.cancelRead('test-$i')));
      await expectLater(
        bridge.call('deleteAllData'),
        throwsA(isA<CoreError>()),
      );
      await expectLater(
        bridge.call('initialize', {'root': '/'}),
        throwsA(isA<CoreError>()),
      );
    },
    skip: !sharedCoreReady(lib),
  );
}
