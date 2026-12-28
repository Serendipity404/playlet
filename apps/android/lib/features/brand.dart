import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../core/core.dart';

const accent = Color(0xffff603d);
ThemeData cinema(bool light) {
  final base = ColorScheme.fromSeed(
    seedColor: accent,
    brightness: light ? Brightness.light : Brightness.dark,
  );
  final colors = base.copyWith(
    primary: light ? const Color(0xffb53310) : const Color(0xffff8265),
    surface: light ? const Color(0xfffaf8f3) : const Color(0xff121214),
    surfaceContainer: light ? const Color(0xfff1eee7) : const Color(0xff212124),
    onSurface: light ? const Color(0xff201e1b) : const Color(0xfffaf7f3),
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
        foregroundColor: const Color(0xff20100d),
        minimumSize: const Size(48, 48),
        textStyle: const TextStyle(fontWeight: FontWeight.bold, fontSize: 15),
      ),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: colors.surfaceContainer,
      border: OutlineInputBorder(
        borderRadius: BorderRadius.circular(16),
        borderSide: BorderSide.none,
      ),
    ),
    navigationBarTheme: NavigationBarThemeData(
      backgroundColor: colors.surface,
      height: 70,
      indicatorColor: accent.withValues(alpha: .19),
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
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.all(18),
    child: Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        Icon(icon, color: Theme.of(context).colorScheme.primary),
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
  );
}

class Brand extends StatelessWidget {
  const Brand({super.key});
  @override
  Widget build(BuildContext context) => Row(
    mainAxisSize: MainAxisSize.min,
    children: [
      ClipRRect(
        borderRadius: BorderRadius.circular(9),
        child: Image.asset('assets/mark.png', width: 32, height: 32),
      ),
      const SizedBox(width: 8),
      const Text(
        'Playlet',
        style: TextStyle(
          fontWeight: FontWeight.w900,
          letterSpacing: -1,
          fontSize: 23,
        ),
      ),
    ],
  );
}

class Cover extends StatefulWidget {
  const Cover(this.bridge, this.drama, {super.key});
  final Core bridge;
  final Json drama;
  @override
  State<Cover> createState() => _CoverState();
}

class _CoverState extends State<Cover> {
  late Future<Uint8List?> image = load();
  Future<Uint8List?> load() async {
    if ((widget.drama['cover'] ?? '') == '') return null;
    final data = await widget.bridge.call('cover', {'drama': widget.drama});
    return base64Decode(data['bytes']);
  }

  @override
  void didUpdateWidget(Cover oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.drama['id'] != widget.drama['id'] ||
        oldWidget.drama['cover'] != widget.drama['cover']) {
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
      child: const Center(
        child: Icon(Icons.movie_filter_outlined, color: accent),
      ),
    );
    return FutureBuilder<Uint8List?>(
      future: image,
      builder: (context, snapshot) =>
          snapshot.connectionState == ConnectionState.done && snapshot.hasData
          ? Image.memory(
              snapshot.data!,
              fit: BoxFit.cover,
              cacheWidth: 480,
              errorBuilder: (_, _, _) => empty,
            )
          : empty,
    );
  }
}
