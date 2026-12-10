package ai.tthoron.core.designsystem.theme

import ai.tthoron.core.designsystem.R
import androidx.compose.material3.Typography
import androidx.compose.ui.text.ExperimentalTextApi
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontVariation
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp

// 04 §3: Inter (Latin) + Noto Sans Bengali + JetBrains Mono, bundled as OFL variable fonts in res/font
// (licenses in core/designsystem/licenses). One Font entry per weight we use, pinned via the wght axis.
private val usedWeights = listOf(FontWeight.Normal, FontWeight.Medium, FontWeight.SemiBold, FontWeight.Bold)

@OptIn(ExperimentalTextApi::class)
private fun variable(res: Int, weights: List<FontWeight> = usedWeights) = weights.map { w ->
    Font(res, weight = w, variationSettings = FontVariation.Settings(FontVariation.weight(w.weight)))
}

/** Latin text. Inter has no Bengali glyphs; those fall back to the system Bengali font character by character. */
val KSans: FontFamily = FontFamily(variable(R.font.inter))

/** Bundled Noto Sans Bengali, for text known to be Bengali (e.g. when the app language is Bangla). */
val KBengali: FontFamily = FontFamily(variable(R.font.noto_sans_bengali))

val KMono: FontFamily = FontFamily(variable(R.font.jetbrains_mono, listOf(FontWeight.Normal, FontWeight.Medium, FontWeight.Bold)))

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
