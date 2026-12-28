import 'dart:async';

import 'package:flutter/material.dart';

import '../core/core.dart';
import 'brand.dart';
import 'library.dart';

class CastSheet extends StatefulWidget {
  const CastSheet({
    super.key,
    required this.bridge,
    required this.media,
    required this.duration,
    required this.onPosition,
  });
  final Core bridge;
  final Json media;
  final int duration;
  final ValueChanged<int> onPosition;
  @override
  State<CastSheet> createState() => _CastSheetState();
}

class _CastSheetState extends State<CastSheet> {
  List<Json> devices = [];
  Json? device;
  Timer? poll;
  String state = '';
  late int duration = widget.duration,
      position = number(widget.media['startMs']);
  int? scrub;
  Object? error;
  bool busy = false;
  int revision = 0;

  @override
  void initState() {
    super.initState();
    send('discover');
  }

  Future<void> stopQuietly() async {
    try {
      await widget.bridge.call('cast', {'command': 'stop'});
    } catch (_) {
      // The receiver may already have disconnected.
    }
  }

  @override
  void dispose() {
    poll?.cancel();
    if (device != null && !stopping) stopQuietly();
    super.dispose();
  }

  bool stopping = false;
  Future<void> send(String command, [Json? target]) async {
    poll?.cancel();
    final id = ++revision;
    final bridge = widget.bridge;
    stopping = command == 'stop';
    if (command != 'status') {
      setState(() {
        busy = true;
        error = null;
      });
    }
    try {
      final result = await bridge.call('cast', {
        'command': command,
        if (target != null) ...{...widget.media, 'device': target['id']},
        if (command == 'seek') 'startMs': scrub,
      });
      if (!mounted) {
        if (command == 'play') {
          try {
            await bridge.call('cast', {'command': 'stop'});
          } catch (_) {}
        }
        return;
      }
      if (revision != id) return;
      error = null;
      if (command == 'discover') {
        devices = items(result).where((d) => (d['id'] ?? '') != '').toList();
      } else if (command == 'stop') {
        device = null;
        Navigator.pop(context);
        return;
      } else {
        if (command == 'play') {
          device = target;
          state = 'PLAYING';
        }
        if (command == 'pause') state = 'PAUSED_PLAYBACK';
        if (command == 'resume') state = 'PLAYING';
        if (command == 'seek') position = scrub ?? position;
        if (result is Map) {
          if (result['state'] != null) {
            state = '${result['state']}'.toUpperCase();
          }
          if (number(result['durationMs']) > 0) {
            duration = number(result['durationMs']);
          }
          if (result['positionMs'] != null) {
            position = number(result['positionMs']).clamp(0, duration);
          }
        }
        widget.onPosition(position);
      }
    } catch (e) {
      if (!mounted || revision != id) return;
      error = e;
    }
    if (!mounted || revision != id) return;
    setState(() {
      busy = stopping = false;
      if (command == 'seek') scrub = null;
    });
    if (device != null) {
      poll = Timer(
        command == 'play' ? Duration.zero : const Duration(seconds: 2),
        () => send('status'),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final paused = state.startsWith('PAUSED');
    final status = paused
        ? '已暂停'
        : const {
                'PLAYING': '播放中',
                'STOPPED': '已停止',
                'TRANSITIONING': '连接中',
              }[state] ??
              '已连接';
    return SafeArea(
      child: ListView(
        shrinkWrap: true,
        padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
        children: [
          ListTile(
            contentPadding: EdgeInsets.zero,
            leading: Icon(
              device == null ? Icons.cast : Icons.cast_connected,
              color: Theme.of(context).colorScheme.primary,
            ),
            title: Text(device?['name'] ?? 'DLNA 投屏'),
            subtitle: Text(
              device == null ? '请将电视和手机连接到同一局域网' : '$status · 关闭面板将结束投屏',
            ),
            trailing: IconButton(
              tooltip: '刷新',
              onPressed: busy
                  ? null
                  : () => send(device == null ? 'discover' : 'status'),
              icon: const Icon(Icons.refresh),
            ),
          ),
          if (busy) const LinearProgressIndicator(),
          if (error != null) Notice(error!),
          if (device == null) ...[
            if (!busy && devices.isEmpty && error == null)
              const Notice('未发现设备，请开启电视的投屏功能后刷新'),
            for (final d in devices)
              ListTile(
                enabled: !busy,
                leading: const Icon(Icons.tv_rounded),
                title: Text(d['name'] ?? '${d['id']}'),
                trailing: const Icon(Icons.chevron_right),
                onTap: () => send('play', d),
              ),
          ] else ...[
            Slider(
              value: (scrub ?? position).clamp(0, duration).toDouble(),
              max: duration.toDouble(),
              onChanged: busy
                  ? null
                  : (ms) => setState(() => scrub = ms.round()),
              onChangeEnd: (_) => send('seek'),
            ),
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [Text(clock(scrub ?? position)), Text(clock(duration))],
            ),
            const SizedBox(height: 12),
            Wrap(
              alignment: WrapAlignment.spaceEvenly,
              spacing: 8,
              children: [
                FilledButton.icon(
                  onPressed: busy
                      ? null
                      : () => send(paused ? 'resume' : 'pause'),
                  icon: Icon(paused ? Icons.play_arrow : Icons.pause),
                  label: Text(paused ? '继续播放' : '暂停投屏'),
                ),
                OutlinedButton.icon(
                  onPressed: busy ? null : () => send('stop'),
                  icon: const Icon(Icons.stop),
                  label: const Text('停止投屏'),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}
