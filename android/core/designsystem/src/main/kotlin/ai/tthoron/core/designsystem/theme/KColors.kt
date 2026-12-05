package ai.tthoron.core.designsystem.theme

import androidx.compose.material3.ColorScheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color

/** Color tokens from docs/specs/04-mobile-ui-spec.md §2.1. Feature code reads these, never raw hex. */
@Immutable
data class KColors(
    val background: Color,
    val surface: Color,
    val surfaceVariant: Color,
    val surfaceContainerHigh: Color,
    val codeBackground: Color,
    val outline: Color,
    val onBackground: Color,
    val onSurfaceVariant: Color,
    val disabled: Color,
    /** Brand. Placeholder hue until the final brand color is chosen (04 §13). */
    val primary: Color,
    val onPrimary: Color,
    /** Send button and primary buttons: black in light, white in dark. */
    val inverse: Color,
    val onInverse: Color,
    val success: Color,
    val warning: Color,
    val danger: Color,
    val scrim: Color,
    val isDark: Boolean,
)

val LightKColors = KColors(
    background = Color(0xFFFFFFFF),
    surface = Color(0xFFFFFFFF),
    surfaceVariant = Color(0xFFF4F4F5),
    surfaceContainerHigh = Color(0xFFECECEE),
    codeBackground = Color(0xFFF6F6F7),
    outline = Color(0xFFE4E4E7),
    onBackground = Color(0xFF0D0D0D),
    onSurfaceVariant = Color(0xFF6B6B73),
    disabled = Color(0xFFC4C4C8),
    primary = Color(0xFF0E8A6B),
    onPrimary = Color(0xFFFFFFFF),
    inverse = Color(0xFF0D0D0D),
    onInverse = Color(0xFFFFFFFF),
    success = Color(0xFF16A34A),
    warning = Color(0xFFD97706),
    danger = Color(0xFFDC2626),
    scrim = Color(0x66000000),
    isDark = false,
)

val DarkKColors = KColors(
    background = Color(0xFF121212),
    surface = Color(0xFF1C1C1E),
    surfaceVariant = Color(0xFF2A2A2D),
    surfaceContainerHigh = Color(0xFF323236),
    codeBackground = Color(0xFF0D0D0F),
    outline = Color(0xFF3A3A3E),
    onBackground = Color(0xFFECECEC),
    onSurfaceVariant = Color(0xFFA1A1AA),
    disabled = Color(0xFF55555B),
    primary = Color(0xFF19C37D),
    onPrimary = Color(0xFF0B2B20),
    inverse = Color(0xFFECECEC),
    onInverse = Color(0xFF0D0D0D),
    success = Color(0xFF4ADE80),
    warning = Color(0xFFFBBF24),
    danger = Color(0xFFF87171),
    scrim = Color(0x99000000),
    isDark = true,
)

/** Maps tokens onto Material 3 roles so stock M3 components (sheets, menus, switches) match. */
internal fun KColors.toColorScheme(): ColorScheme {
    val base = if (isDark) darkColorScheme() else lightColorScheme()
    return base.copy(
        primary = primary,
        onPrimary = onPrimary,
        primaryContainer = surfaceVariant,
        onPrimaryContainer = onBackground,
        secondary = onSurfaceVariant,
        onSecondary = background,
        secondaryContainer = surfaceContainerHigh,
        onSecondaryContainer = onBackground,
        background = background,
        onBackground = onBackground,
        surface = surface,
        onSurface = onBackground,
        surfaceVariant = surfaceVariant,
        onSurfaceVariant = onSurfaceVariant,
        surfaceTint = Color.Transparent,
        surfaceBright = surface,
        surfaceDim = background,
        surfaceContainerLowest = background,
        surfaceContainerLow = surface,
        surfaceContainer = surface,
        surfaceContainerHigh = surfaceContainerHigh,
        surfaceContainerHighest = surfaceVariant,
        inverseSurface = inverse,
        inverseOnSurface = onInverse,
        inversePrimary = primary,
        outline = outline,
        outlineVariant = outline,
        error = danger,
        onError = Color.White,
        scrim = scrim,
    )
}
