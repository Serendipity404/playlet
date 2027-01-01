import 'dart:typed_data';
import 'dart:ui' show ImageFilter;

import 'package:flutter/material.dart';

import '../core/core.dart';
import 'library.dart';

const accent = Color(0xffedb481);
const playletInk = Color(0xff26180e);

ThemeData cinema(bool light) {
  final base = ColorScheme.fromSeed(
    seedColor: accent,
    brightness: light ? Brightness.light : Brightness.dark,
  );
  final colors = base.copyWith(
    primary: light ? const Color(0xff804422) : accent,
    onPrimary: light ? Colors.white : playletInk,
    primaryContainer: light ? const Color(0xfff0e0d0) : const Color(0xff342a21),
    onPrimaryContainer: light ? const Color(0xff804422) : accent,
    surface: light ? const Color(0xfff4f0e8) : const Color(0xff171613),
    surfaceContainerLow: light
        ? const Color(0xfffbf8f2)
        : const Color(0xff1c1a17),
    surfaceContainer: light ? const Color(0xffebe4d9) : const Color(0xff201e1b),
    surfaceContainerHigh: light
        ? const Color(0xffe6ded1)
        : const Color(0xff2c2823),
    onSurface: light ? const Color(0xff25211d) : const Color(0xfff4ece1),
    onSurfaceVariant: light ? const Color(0xff655d53) : const Color(0xffbdb0a1),
    outlineVariant: light ? const Color(0xffddd3c5) : const Color(0xff39332c),
  );
  final corners = RoundedRectangleBorder(
    borderRadius: BorderRadius.circular(10),
  );
  return ThemeData(
    useMaterial3: true,
    colorScheme: colors,
    scaffoldBackgroundColor: colors.surface,
    appBarTheme: AppBarTheme(
      backgroundColor: colors.surface,
      surfaceTintColor: Colors.transparent,
      centerTitle: false,
      titleTextStyle: TextStyle(
        fontWeight: FontWeight.w800,
        fontSize: 21,
        color: colors.onSurface,
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: accent,
        foregroundColor: playletInk,
        minimumSize: const Size(48, 48),
        shape: corners,
        textStyle: const TextStyle(fontWeight: FontWeight.w700, fontSize: 15),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        shape: corners,
        minimumSize: const Size(48, 44),
      ),
    ),
    cardTheme: CardThemeData(
      color: colors.surfaceContainerLow,
      elevation: 0,
      shape: corners.copyWith(side: BorderSide(color: colors.outlineVariant)),
    ),
    dividerTheme: DividerThemeData(color: colors.outlineVariant),
    chipTheme: ChipThemeData(
      backgroundColor: colors.surface,
      selectedColor: colors.primaryContainer,
      side: BorderSide(color: colors.outlineVariant),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: colors.surfaceContainerLow,
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: BorderSide(color: colors.outlineVariant),
      ),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(10),
        borderSide: BorderSide(color: colors.outlineVariant),
      ),
    ),
    tabBarTheme: TabBarThemeData(
      labelStyle: const TextStyle(fontWeight: FontWeight.w700),
      indicatorSize: TabBarIndicatorSize.label,
      dividerColor: colors.outlineVariant,
    ),
    listTileTheme: const ListTileThemeData(
      minTileHeight: 52,
      horizontalTitleGap: 12,
    ),
    navigationBarTheme: NavigationBarThemeData(
      backgroundColor: colors.surfaceContainerLow,
      height: 62,
      elevation: 0,
      indicatorShape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(8),
      ),
      indicatorColor: colors.primaryContainer,
      iconTheme: WidgetStateProperty.resolveWith(
        (states) => IconThemeData(
          color: states.contains(WidgetState.selected)
              ? colors.primary
              : colors.onSurfaceVariant,
        ),
      ),
    ),
  );
}

void feedbackMessage(BuildContext context, Object message) {
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(content: Text('$message'), behavior: SnackBarBehavior.floating),
    );
}

class SectionHeading extends StatelessWidget {
  const SectionHeading(this.label, {super.key});
  final String label;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(4, 18, 4, 8),
    child: Semantics(
      header: true,
      child: Text(
        label,
        style: Theme.of(context).textTheme.titleSmall?.copyWith(
          color: Theme.of(context).colorScheme.onSurfaceVariant,
          fontWeight: FontWeight.w700,
        ),
      ),
    ),
  );
}

class Notice extends StatelessWidget {
  const Notice(
    this.message, {
    super.key,
    this.retry,
    this.icon = Icons.info_outline_rounded,
  });
  final Object message;
  final VoidCallback? retry;
  final IconData icon;
  @override
  Widget build(BuildContext context) => Semantics(
    liveRegion: true,
    child: Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 460),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 22, horizontal: 16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Icon(icon, color: Theme.of(context).colorScheme.onSurfaceVariant),
              const SizedBox(height: 10),
              Text('$message', textAlign: TextAlign.center),
              if (retry != null)
                TextButton.icon(
                  onPressed: retry,
                  icon: const Icon(Icons.refresh),
                  label: const Text('重试'),
                ),
            ],
          ),
        ),
      ),
    ),
  );
}

class Brand extends StatelessWidget {
  const Brand({super.key});
  @override
  Widget build(BuildContext context) => Row(
    mainAxisSize: MainAxisSize.min,
    children: [
      Image.asset(
        'assets/mark.png',
        width: 33,
        height: 33,
        excludeFromSemantics: true,
      ),
      const SizedBox(width: 8),
      const Text(
        'Playlet',
        style: TextStyle(
          fontWeight: FontWeight.w700,
          letterSpacing: -.8,
          fontSize: 22,
        ),
      ),
    ],
  );
}

class VisualPrivacyToggle extends StatelessWidget {
  const VisualPrivacyToggle(this.library, {super.key});
  final Library library;

  @override
  Widget build(BuildContext context) {
    if (library.bridge.family) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: library,
      builder: (context, _) => IconButton(
        tooltip: library.visualPrivacy ? '限制级画面模糊已开启' : '限制级画面模糊已关闭',
        isSelected: library.visualPrivacy,
        icon: const Icon(Icons.visibility_off_outlined, size: 20),
        selectedIcon: const Icon(Icons.visibility_outlined, size: 20),
        onPressed: library.privacySaving
            ? null
            : () async {
                try {
                  await library.toggleVisualPrivacy();
                } catch (_) {
                  if (context.mounted) feedbackMessage(context, '模糊设置保存失败');
                }
              },
      ),
    );
  }
}

class PrivateVisual extends StatelessWidget {
  const PrivateVisual(
    this.library,
    this.source, {
    required this.child,
    super.key,
  });
  final Library library;
  final String source;
  final Widget child;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: library,
    child: child,
    builder: (context, child) {
      final obscured = library.obscures(source);
      return ClipRect(
        child: Stack(
          fit: StackFit.expand,
          children: [
            ImageFiltered(
              enabled: obscured,
              imageFilter: ImageFilter.blur(sigmaX: 32, sigmaY: 32),
              child: child,
            ),
            if (obscured)
              const IgnorePointer(child: ColoredBox(color: Color(0xe61b1d22))),
          ],
        ),
      );
    },
  );
}

class Cover extends StatefulWidget {
  const Cover(
    this.library,
    this.drama, {
    this.refreshHistory = false,
    super.key,
  });
  final Library library;
  final Json drama;
  final bool refreshHistory;
  @override
  State<Cover> createState() => _CoverState();
}

class _CoverState extends State<Cover> {
  late Future<Uint8List?> image = load();
  Future<Uint8List?> load() async {
    if (widget.drama['source'] == 'playlet' ||
        (!widget.refreshHistory && (widget.drama['cover'] ?? '') == '')) {
      return null;
    }
    return widget.library.bridge.cover(
      widget.drama,
      refreshHistory: widget.refreshHistory,
    );
  }

  @override
  void didUpdateWidget(Cover oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.drama['id'] != widget.drama['id'] ||
        oldWidget.drama['cover'] != widget.drama['cover'] ||
        oldWidget.refreshHistory != widget.refreshHistory) {
      // Keep the new request lazy for the bundled short film.
      image = widget.drama['source'] == 'playlet' ? Future.value() : load();
    }
  }

  @override
  Widget build(BuildContext context) {
    if (widget.drama['source'] == 'playlet') {
      return Image.asset('assets/cloud.jpg', fit: BoxFit.cover);
    }
    final empty = ColoredBox(
      color: Theme.of(context).colorScheme.surfaceContainer,
      child: Center(
        child: Icon(
          Icons.movie_outlined,
          color: Theme.of(context).colorScheme.onSurfaceVariant,
        ),
      ),
    );
    final unavailable = ColoredBox(
      color: Theme.of(context).colorScheme.surfaceContainer,
      child: Center(
        child: Text('封面不可用', style: Theme.of(context).textTheme.labelSmall),
      ),
    );
    return FutureBuilder<Uint8List?>(
      future: image,
      builder: (context, snapshot) {
        if (snapshot.connectionState != ConnectionState.done) return empty;
        if (snapshot.hasError) return unavailable;
        final bytes = snapshot.data;
        if (bytes == null) return empty;
        if (bytes.isEmpty) return unavailable;
        return PrivateVisual(
          widget.library,
          widget.drama['source'] ?? '',
          child: Image.memory(
            bytes,
            fit: BoxFit.cover,
            cacheWidth: 480,
            errorBuilder: (_, _, _) => unavailable,
          ),
        );
      },
    );
  }
}
