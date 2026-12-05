package ai.tthoron.core.designsystem.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf

private val LocalKColors = staticCompositionLocalOf { LightKColors }

/**
 * App theme. [darkTheme] is resolved by :app from the user's System / Light / Dark setting.
 * Dynamic color is intentionally off (04 §2).
 */
@Composable
fun KTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit,
) {
    val colors = if (darkTheme) DarkKColors else LightKColors
    CompositionLocalProvider(LocalKColors provides colors) {
        MaterialTheme(
            colorScheme = colors.toColorScheme(),
            typography = KTypography,
            shapes = KMaterialShapes,
            content = content,
        )
    }
}

object KTheme {
    val colors: KColors
        @Composable @ReadOnlyComposable get() = LocalKColors.current
}
