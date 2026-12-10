import 'dart:ui' show lerpDouble;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

/// "Buku Jaga" design tokens (TAQ-42, mirrored from the web tokens in
/// web/src/index.css): warm paper, ink actions, mono for evidence, muted
/// status colours, no gradients. Read them with `context.buku`; both themes
/// are registered as a [ThemeExtension] so widgets follow the system mode.
@immutable
class BukuColors extends ThemeExtension<BukuColors> {
  const BukuColors({
    required this.paper,
    required this.surface,
    required this.text,
    required this.muted,
    required this.border,
    required this.borderStrong,
    required this.action,
    required this.actionFg,
    required this.focus,
    required this.ok,
    required this.okBg,
    required this.warn,
    required this.warnBg,
    required this.overdue,
    required this.overdueBg,
    required this.danger,
    required this.dangerBg,
    required this.sos,
    required this.sosFg,
    this.radius = BukuRadius.small,
    this.cardRadius = BukuRadius.card,
    this.sans = BukuText.sans,
    this.graphite = false,
  });

  final Color paper, surface, text, muted, border, borderStrong, action, actionFg, focus;
  final Color ok, okBg, warn, warnBg, overdue, overdueBg, danger, dangerBg, sos, sosFg;

  /// Corner radius of inputs, buttons and chips, and of cards and dialogs.
  /// Buku Jaga: 6 and 10. Graphite: 0 (every corner sharp).
  final double radius, cardRadius;

  /// UI font family: IBM Plex Sans (Buku Jaga) or Archivo (Graphite).
  final String sans;

  /// True for the Night Watch · Graphite brand (D-121): widgets with a
  /// brand-specific form (cut-corner main action, square status marks, the
  /// Patrol Line) read this instead of comparing colours.
  final bool graphite;

  static const light = BukuColors(
    paper: Color(0xFFF5F2EA),
    surface: Color(0xFFFFFDF8),
    text: Color(0xFF15181E),
    muted: Color(0xFF5B6068),
    border: Color(0xFFDDD8CC),
    borderStrong: Color(0xFF8F8A7C),
    action: Color(0xFF1B2A4A),
    actionFg: Color(0xFFFFFFFF),
    focus: Color(0xFF1B2A4A),
    ok: Color(0xFF1E6B4A),
    okBg: Color(0xFFE4F0E8),
    warn: Color(0xFF7A4F00),
    warnBg: Color(0xFFF6E7C1),
    overdue: Color(0xFF9A3D0C),
    overdueBg: Color(0xFFF9E4D6),
    danger: Color(0xFFA4191F),
    dangerBg: Color(0xFFF8DDDC),
    sos: Color(0xFFC01B2C),
    sosFg: Color(0xFFFFFFFF),
  );

  static const dark = BukuColors(
    paper: Color(0xFF0E1116),
    surface: Color(0xFF161A21),
    text: Color(0xFFECE9E1),
    muted: Color(0xFF9AA0AA),
    border: Color(0xFF2A2F38),
    borderStrong: Color(0xFF7C828D),
    action: Color(0xFFECE9E1),
    actionFg: Color(0xFF0E1116),
    focus: Color(0xFFECE9E1),
    ok: Color(0xFF5FC59A),
    okBg: Color(0xFF14281F),
    warn: Color(0xFFE2B24A),
    warnBg: Color(0xFF2E2410),
    overdue: Color(0xFFF08A4B),
    overdueBg: Color(0xFF301D10),
    danger: Color(0xFFFF7B7B),
    dangerBg: Color(0xFF321517),
    sos: Color(0xFFD6293B),
    sosFg: Color(0xFFFFFFFF),
  );

  /// "Night Watch · Graphite" v1.1 (D-121; same values as the web's
  /// `.theme-graphite`, D-106): gray from
  /// the logo's Garda Slate with the blue pulled back, graphite marks active
  /// and live, colour is status only, SOS red #D92D30 with white (4.8:1).
  static const graphiteLight = BukuColors(
    paper: Color(0xFFF6F7F8),
    surface: Color(0xFFFFFFFF),
    text: Color(0xFF16191E),
    muted: Color(0xFF686F7B),
    border: Color(0xFFE2E5EA),
    borderStrong: Color(0xFF7E8591),
    action: Color(0xFF16191E),
    actionFg: Color(0xFFFFFFFF),
    focus: Color(0xFF16191E),
    ok: Color(0xFF1E6B4A),
    okBg: Color(0xFFE4F1E9),
    warn: Color(0xFF7A4F00),
    warnBg: Color(0xFFF8EAC8),
    overdue: Color(0xFF9A3D0C),
    overdueBg: Color(0xFFFAE6D8),
    danger: Color(0xFFA4191F),
    dangerBg: Color(0xFFF9DFDE),
    sos: Color(0xFFD92D30),
    sosFg: Color(0xFFFFFFFF),
    radius: 0,
    cardRadius: 0,
    sans: BukuText.archivo,
    graphite: true,
  );

  /// Graphite at night: Graphite 925 page, 900 cards, Frost text, white marks
  /// active and live (the main action is white with graphite text).
  static const graphiteDark = BukuColors(
    paper: Color(0xFF1C1F25),
    surface: Color(0xFF23272E),
    text: Color(0xFFE2E9F1),
    muted: Color(0xFF959BA6),
    border: Color(0xFF333840),
    borderStrong: Color(0xFF747B87),
    action: Color(0xFFFFFFFF),
    actionFg: Color(0xFF16191E),
    focus: Color(0xFFFFFFFF),
    ok: Color(0xFF5BD08E),
    okBg: Color(0xFF162C21),
    warn: Color(0xFFF5B547),
    warnBg: Color(0xFF302612),
    overdue: Color(0xFFF08A4B),
    overdueBg: Color(0xFF321F12),
    danger: Color(0xFFFF7A7C),
    dangerBg: Color(0xFF34181A),
    sos: Color(0xFFD92D30),
    sosFg: Color(0xFFFFFFFF),
    radius: 0,
    cardRadius: 0,
    sans: BukuText.archivo,
    graphite: true,
  );

  @override
  BukuColors copyWith() => this;

  @override
  BukuColors lerp(ThemeExtension<BukuColors>? other, double t) {
    if (other is! BukuColors) return this;
    Color l(Color a, Color b) => Color.lerp(a, b, t)!;
    return BukuColors(
      paper: l(paper, other.paper),
      surface: l(surface, other.surface),
      text: l(text, other.text),
      muted: l(muted, other.muted),
      border: l(border, other.border),
      borderStrong: l(borderStrong, other.borderStrong),
      action: l(action, other.action),
      actionFg: l(actionFg, other.actionFg),
      focus: l(focus, other.focus),
      ok: l(ok, other.ok),
      okBg: l(okBg, other.okBg),
      warn: l(warn, other.warn),
      warnBg: l(warnBg, other.warnBg),
      overdue: l(overdue, other.overdue),
      overdueBg: l(overdueBg, other.overdueBg),
      danger: l(danger, other.danger),
      dangerBg: l(dangerBg, other.dangerBg),
      sos: l(sos, other.sos),
      sosFg: l(sosFg, other.sosFg),
      radius: lerpDouble(radius, other.radius, t)!,
      cardRadius: lerpDouble(cardRadius, other.cardRadius, t)!,
      sans: t < 0.5 ? sans : other.sans,
      graphite: t < 0.5 ? graphite : other.graphite,
    );
  }
}

extension BukuContext on BuildContext {
  /// Tokens of the active (light or dark) theme.
  BukuColors get buku => Theme.of(this).extension<BukuColors>() ?? BukuColors.light;
}

/// Type helpers. Evidence (hash, time, GPS, counts) is always mono with
/// tabular figures; everything else is IBM Plex Sans.
class BukuText {
  static const sans = 'IBM Plex Sans';
  static const monoFamily = 'IBM Plex Mono';

  /// UI font of the Graphite brand (D-121): one variable file.
  static const archivo = 'Archivo';

  /// Width of Graphite headings: 112-125 % echoes the logo's extended
  /// letterforms (`--font-stretch-display` in garda-tokens.css).
  static const double headingWidth = 112;

  /// Variable-font axes for Archivo. Flutter maps `fontWeight` to the `wght`
  /// axis itself (and an explicit `wght` would override a child's
  /// fontWeight), so only the width is set, and only when it is not 100.
  static List<FontVariation>? axes(String family, {double width = 100}) =>
      family == archivo && width != 100 ? [FontVariation.width(width)] : null;

  /// A UI text style in the theme's font: Plex Sans for Buku Jaga, Archivo
  /// (with its weight and width axes) for Graphite. [heading] widens Archivo.
  static TextStyle ui(BukuColors c,
          {double size = 16, FontWeight weight = FontWeight.w400, Color? color, double? height, double? spacing, bool heading = false}) =>
      TextStyle(
        fontFamily: c.sans,
        fontSize: size,
        fontWeight: weight,
        fontVariations: axes(c.sans, width: heading ? headingWidth : 100),
        color: color ?? c.text,
        height: height,
        letterSpacing: spacing,
      );

  static TextStyle mono(BukuColors c, {double size = 16, FontWeight weight = FontWeight.w500, Color? color}) => TextStyle(
        fontFamily: monoFamily,
        fontSize: size,
        fontWeight: weight,
        color: color ?? c.text,
        height: 1.35,
        fontFeatures: const [FontFeature.tabularFigures()],
      );
}

/// Radii (4 pt grid): 6 for inputs, buttons and chips, 10 for cards.
class BukuRadius {
  static const small = 6.0;
  static const card = 10.0;
}

/// Minimum touch target on the shared tablet (TAQ-42: 56 dp).
const double kMinTouch = 56;

/// Legacy light-only constants kept so screens not yet moved to
/// `context.buku` still compile and read as Buku Jaga in the light theme.
/// New code must use `context.buku`; these do NOT follow dark mode. The setup
/// and report screens may not use them (`test/screen_colors_test.dart`, D-090).
class AppColors {
  static const ink = Color(0xFF1B2A4A);
  static const ink800 = Color(0xFF15213B);
  static const ink700 = Color(0xFF3A4B70);

  static const primary = Color(0xFF1B2A4A);
  static const primary50 = Color(0xFFEEF1F6);
  static const primary100 = Color(0xFFDDE3EE);
  static const primary400 = Color(0xFF5C6E91);
  static const primary700 = Color(0xFF15213B);

  static const bg = Color(0xFFF5F2EA);
  static const surface = Color(0xFFFFFDF8);
  static const border = Color(0xFFDDD8CC);
  static const text = Color(0xFF15181E);
  static const textMuted = Color(0xFF5B6068);
  static const textSubtle = Color(0xFF5B6068);

  static const ok = Color(0xFF1E6B4A);
  static const okBg = Color(0xFFE4F0E8);
  static const warn = Color(0xFF7A4F00);
  static const warnBg = Color(0xFFF6E7C1);
  static const overdue = Color(0xFF9A3D0C);
  static const overdueBg = Color(0xFFF9E4D6);
  static const danger = Color(0xFFA4191F);
  static const dangerBg = Color(0xFFF8DDDC);
  static const sos = Color(0xFFC01B2C);
}

class AppTheme {
  static ThemeData light() => _build(BukuColors.light, Brightness.light);
  static ThemeData dark() => _build(BukuColors.dark, Brightness.dark);

  /// Night Watch · Graphite (D-121), used inside a `GraphiteScope`.
  static ThemeData graphiteLight() => _graphiteLight ??= _build(BukuColors.graphiteLight, Brightness.light);
  static ThemeData graphiteDark() => _graphiteDark ??= _build(BukuColors.graphiteDark, Brightness.dark);
  static ThemeData? _graphiteLight, _graphiteDark;

  static ThemeData _build(BukuColors c, Brightness b) {
    final scheme = ColorScheme(
      brightness: b,
      primary: c.action,
      onPrimary: c.actionFg,
      secondary: c.action,
      onSecondary: c.actionFg,
      error: c.danger,
      onError: c.paper,
      surface: c.surface,
      onSurface: c.text,
      onSurfaceVariant: c.muted,
      outline: c.border,
      outlineVariant: c.border,
      surfaceTint: Colors.transparent,
      surfaceContainerLowest: c.paper,
      surfaceContainerLow: c.surface,
      surfaceContainer: c.surface,
      surfaceContainerHigh: c.surface,
      surfaceContainerHighest: c.paper,
    );
    final small = BorderRadius.circular(c.radius);
    final card = BorderRadius.circular(c.cardRadius);
    final base = ThemeData(
      useMaterial3: true,
      brightness: b,
      colorScheme: scheme,
      fontFamily: c.sans,
      scaffoldBackgroundColor: c.paper,
      materialTapTargetSize: MaterialTapTargetSize.padded,
      splashFactory: NoSplash.splashFactory,
      extensions: [c],
    );
    TextStyle ts(double size, FontWeight w, {Color? color, double height = 1.4, double spacing = 0, bool heading = false}) =>
        BukuText.ui(c, size: size, weight: w, color: color, height: height, spacing: spacing, heading: heading);
    const minBtn = WidgetStatePropertyAll(Size(64, kMinTouch));
    final btnShape = WidgetStatePropertyAll<OutlinedBorder>(RoundedRectangleBorder(borderRadius: small));
    final btnText = WidgetStatePropertyAll(ts(16, FontWeight.w600));
    final focusSide = BorderSide(color: c.focus, width: 2);

    return base.copyWith(
      textTheme: base.textTheme.apply(fontFamily: c.sans, bodyColor: c.text, displayColor: c.text).copyWith(
            headlineMedium: ts(28, FontWeight.w600, height: 1.2, heading: true, spacing: c.graphite ? -0.4 : 0),
            titleLarge: ts(20, FontWeight.w600, height: 1.3, heading: true),
            titleMedium: ts(16, FontWeight.w600),
            bodyLarge: ts(18, FontWeight.w400),
            bodyMedium: ts(16, FontWeight.w400),
            bodySmall: ts(14, FontWeight.w400, color: c.muted, height: 1.35),
            labelLarge: ts(16, FontWeight.w600),
            labelMedium: ts(14, FontWeight.w500, color: c.muted),
          ),
      appBarTheme: AppBarTheme(
        backgroundColor: c.surface,
        foregroundColor: c.text,
        elevation: 0,
        scrolledUnderElevation: 0,
        surfaceTintColor: Colors.transparent,
        centerTitle: false,
        shape: Border(bottom: BorderSide(color: c.border)),
        titleTextStyle: ts(20, FontWeight.w600, height: 1.3, heading: true),
        systemOverlayStyle: b == Brightness.dark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark,
      ),
      cardTheme: CardThemeData(
        color: c.surface,
        elevation: 0,
        margin: EdgeInsets.zero,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(borderRadius: card, side: BorderSide(color: c.border)),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: ButtonStyle(
          minimumSize: minBtn,
          padding: const WidgetStatePropertyAll(EdgeInsets.symmetric(horizontal: 24)),
          shape: btnShape,
          textStyle: btnText,
          elevation: const WidgetStatePropertyAll(0),
          backgroundColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.disabled) ? c.border : c.action),
          foregroundColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.disabled) ? c.muted : c.actionFg),
          side: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.focused) ? focusSide : null),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: ButtonStyle(
          minimumSize: minBtn,
          padding: const WidgetStatePropertyAll(EdgeInsets.symmetric(horizontal: 22)),
          shape: btnShape,
          textStyle: btnText,
          foregroundColor: WidgetStatePropertyAll(c.text),
          side: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.focused) ? focusSide : BorderSide(color: c.borderStrong)),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: ButtonStyle(
          minimumSize: minBtn,
          padding: const WidgetStatePropertyAll(EdgeInsets.symmetric(horizontal: 16)),
          shape: btnShape,
          textStyle: btnText,
          foregroundColor: WidgetStatePropertyAll(c.text),
        ),
      ),
      iconButtonTheme: IconButtonThemeData(
        style: ButtonStyle(
          minimumSize: const WidgetStatePropertyAll(Size(kMinTouch, kMinTouch)),
          shape: btnShape,
          foregroundColor: WidgetStatePropertyAll(c.text),
        ),
      ),
      listTileTheme: ListTileThemeData(minVerticalPadding: 12, minTileHeight: kMinTouch, iconColor: c.text, textColor: c.text),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: c.surface,
        contentPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 16),
        border: OutlineInputBorder(borderRadius: small, borderSide: BorderSide(color: c.borderStrong)),
        enabledBorder: OutlineInputBorder(borderRadius: small, borderSide: BorderSide(color: c.borderStrong)),
        focusedBorder: OutlineInputBorder(borderRadius: small, borderSide: focusSide),
        errorBorder: OutlineInputBorder(borderRadius: small, borderSide: BorderSide(color: c.danger)),
        focusedErrorBorder: OutlineInputBorder(borderRadius: small, borderSide: BorderSide(color: c.danger, width: 2)),
        labelStyle: ts(16, FontWeight.w400, color: c.muted),
        hintStyle: ts(16, FontWeight.w400, color: c.muted),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: c.action,
        contentTextStyle: ts(16, FontWeight.w500, color: c.actionFg),
        actionTextColor: c.actionFg,
        shape: RoundedRectangleBorder(borderRadius: small),
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: c.surface,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(borderRadius: card, side: BorderSide(color: c.border)),
      ),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: c.surface,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(c.cardRadius)), side: BorderSide(color: c.border)),
      ),
      dividerTheme: DividerThemeData(color: c.border, space: 1, thickness: 1),
      chipTheme: base.chipTheme.copyWith(
        backgroundColor: c.surface,
        side: BorderSide(color: c.border),
        labelStyle: ts(14, FontWeight.w500),
        shape: RoundedRectangleBorder(borderRadius: small),
      ),
    );
  }
}
