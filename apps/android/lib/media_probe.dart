import 'dart:async';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:video_player/video_player.dart';

// Standalone entry point for scripts/probe_android.py. No Playlet state or APIs.
void main() => runApp(const MaterialApp(home: _Probe()));

class _Probe extends StatefulWidget {
  const _Probe();

  @override
  State<_Probe> createState() => _ProbeState();
}

class _ProbeState extends State<_Probe> {
  static final _base = Uri.parse('http://127.0.0.1:38473/');
  final _video = GlobalKey();
  final _http = HttpClient()..findProxy = (_) => 'DIRECT';
  VideoPlayerController? _player;
  String _stage = 'start';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _run());
  }

  Future<void> _report(String message) async {
    final request = await _http.postUrl(_base.resolve('result'));
    request.contentLength = message.length;
    request.write(message);
    await (await request.close()).drain<void>();
  }

  // Check just the texture, excluding the scaffold and text. Both fixtures
  // contain contrasting colors. An initialized but blank player must fail.
  Future<bool> _hasPicture() async {
    await WidgetsBinding.instance.endOfFrame;
    final boundary =
        _video.currentContext!.findRenderObject()! as RenderRepaintBoundary;
    final image = await boundary.toImage(pixelRatio: 64 / boundary.size.width);
    try {
      final data = await image.toByteData(format: ui.ImageByteFormat.rawRgba);
      if (data == null) return false;
      var low = 255;
      var high = 0;
      for (var i = 0; i < data.lengthInBytes; i += 4) {
        if (data.getUint8(i + 3) < 250) continue;
        final green = data.getUint8(i + 1);
        if (green < low) low = green;
        if (green > high) high = green;
      }
      return high - low > 32;
    } finally {
      image.dispose();
    }
  }

  Future<void> _check(String file, int height) async {
    _stage = '$file initialize';
    final player = VideoPlayerController.networkUrl(
      _base.resolve(file),
      videoPlayerOptions: VideoPlayerOptions(mixWithOthers: true),
    );
    try {
      await player.initialize();
      await player.setVolume(0);
      if (player.value.size.height != height) throw StateError('size');
      setState(() => _player = player);
      _stage = '$file frame';
      await player.play();
      while (!await _hasPicture()) {
        await Future<void>.delayed(const Duration(milliseconds: 100));
      }
      final first = (await player.position)!.inMilliseconds;
      if (first >= 5000) throw StateError('late frame');
      await _report('$_stage ${first}ms');

      _stage = '$file seek';
      await player.pause();
      await player.seekTo(const Duration(seconds: 6));
      final seek = (await player.position)!.inMilliseconds;
      if ((seek - 6000).abs() > 500) throw StateError('seek');
      await player.play();
      await Future<void>.delayed(const Duration(seconds: 1));
      final resumed = (await player.position)!.inMilliseconds;
      if (resumed < seek + 300 || !await _hasPicture()) {
        throw StateError('resume');
      }
      await _report('$_stage ${seek}ms resumed ${resumed}ms');
    } finally {
      setState(() => _player = null);
      await WidgetsBinding.instance.endOfFrame;
      await player.dispose();
    }
  }

  Future<void> _run() async {
    try {
      await _report('start');
      for (final (file, height) in [
        ('cloud-360.mp4', 360),
        ('cloud-540.mp4', 540),
        ('sea-360.m3u8', 360),
      ]) {
        await _check(file, height).timeout(const Duration(seconds: 20));
      }
      await _report('pass');
    } catch (error) {
      await _report('fail $_stage ${error.runtimeType}');
    } finally {
      _http.close();
    }
  }

  @override
  Widget build(BuildContext context) {
    final player = _player;
    return Scaffold(
      backgroundColor: Colors.black,
      body: Center(
        child: player == null
            ? const SizedBox.shrink()
            : AspectRatio(
                aspectRatio: player.value.aspectRatio,
                child: RepaintBoundary(key: _video, child: VideoPlayer(player)),
              ),
      ),
    );
  }
}
