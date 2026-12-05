package ai.tthoron.core.designsystem.theme

import androidx.compose.material3.Typography
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

// 04 §3 specifies Inter (Latin) + Noto Sans Bengali + JetBrains Mono.
// TODO(APP-003): bundle the OFL font files in res/font and point these families at them.
// Until then the system sans (Roboto / Noto Sans Bengali on device) is used.
val KSans: FontFamily = FontFamily.SansSerif
val KMono: FontFamily = FontFamily.Monospace

private fun style(size: Int, line: Int, weight: FontWeight, family: FontFamily = KSans) =
    TextStyle(fontFamily = family, fontSize = size.sp, lineHeight = line.sp, fontWeight = weight)

internal val KTypography = Typography(
    displaySmall = style(28, 36, FontWeight.SemiBold),
    headlineSmall = style(22, 28, FontWeight.SemiBold),
    titleLarge = style(20, 28, FontWeight.SemiBold),
    titleMedium = style(17, 24, FontWeight.SemiBold),
    titleSmall = style(15, 20, FontWeight.SemiBold),
    bodyLarge = style(16, 26, FontWeight.Normal),
    bodyMedium = style(15, 22, FontWeight.Normal),
    bodySmall = style(13, 18, FontWeight.Normal),
    labelLarge = style(15, 20, FontWeight.Medium),
    labelMedium = style(13, 16, FontWeight.Medium),
    labelSmall = style(11, 14, FontWeight.Medium),
)

/** Code text (blocks and inline). */
val KCodeStyle: TextStyle = style(14, 22, FontWeight.Normal, KMono)
