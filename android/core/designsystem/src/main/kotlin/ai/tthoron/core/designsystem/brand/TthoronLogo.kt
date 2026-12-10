package ai.tthoron.core.designsystem.brand

import android.provider.Settings
import androidx.compose.animation.core.EaseInOut
import androidx.compose.animation.core.InfiniteRepeatableSpec
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** Brand colors from the splash design. Masters: the SVG files in brand/logo. */
object TthoronBrand {
    val Accent = Color(0xFFFFB020)
    val Ink = Color(0xFFF4F2EC)
    val Night = Color(0xFF0D1117)
    val Disc = Color(0xFF1A1F2B)
    val Track = Color(0xFF232A36)
}

private object BrandPaths {
    val spark: Path = PathParser().parsePathString(BrandGeometry.SPARK).toPath()
    val letters: Path = PathParser().parsePathString(BrandGeometry.LETTERS).toPath()
    val badgeText: Path = PathParser().parsePathString(BrandGeometry.BADGE_TEXT).toPath()
}

/** True when the user turned animations off (Settings → Accessibility → Remove animations). */
@Composable
fun rememberReducedMotion(): Boolean {
    val context = LocalContext.current
    return remember {
        Settings.Global.getFloat(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f
    }
}

/** The design's twinkle: scale 1 → 0.75 and rotate 0 → 45° and back, 2.2 s, ease-in-out. */
@Composable
internal fun rememberTwinkle(enabled: Boolean): State<Float> {
    if (!enabled) return rememberUpdatedState(0f)
    val t = rememberInfiniteTransition(label = "twinkle")
    return t.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = InfiniteRepeatableSpec(tween(1100, easing = EaseInOut), RepeatMode.Reverse),
        label = "twinkle",
    )
}

/** Draws the spark in a [size] box at [topLeft]; [twinkle] 0..1 shrinks and turns it. */
private fun DrawScope.spark(topLeft: Offset, size: Float, color: Color, twinkle: Float) {
    val s = size / 76f
    val c = Offset(topLeft.x + size / 2, topLeft.y + size / 2)
    rotate(45f * twinkle, pivot = c) {
        scale(1f - 0.25f * twinkle, pivot = c) {
            translate(topLeft.x - 22f * s, topLeft.y - 22f * s) {
                scale(s, pivot = Offset.Zero) { drawPath(BrandPaths.spark, color) }
            }
        }
    }
}

/** The spark mark: amber spark on a dark disc. */
@Composable
fun TthoronMark(modifier: Modifier = Modifier, size: Dp = 48.dp, animate: Boolean = false) {
    val twinkle by rememberTwinkle(animate && !rememberReducedMotion())
    Canvas(modifier.size(size).semantics { contentDescription = "Tthoron AI" }) {
        val u = this.size.minDimension / 120f
        drawCircle(TthoronBrand.Disc, radius = 54f * u)
        // Design: the spark is scaled 1.15 about the centre of the 120 grid (22..98 → 16.3..103.7).
        val box = 76f * 1.15f * u
        spark(Offset(center.x - box / 2, center.y - box / 2), box, TthoronBrand.Accent, twinkle)
    }
}

/**
 * The wordmark "tth✦ron ai", outlined from Space Grotesk Bold. [fontSize] is the design's font
 * size (46 on the splash); the drawn height is about 0.74 × that.
 */
@Composable
fun TthoronWordmark(
    modifier: Modifier = Modifier,
    fontSize: Dp = 24.dp,
    ink: Color = TthoronBrand.Ink,
    animate: Boolean = false,
) {
    val twinkle by rememberTwinkle(animate && !rememberReducedMotion())
    val g = BrandGeometry
    Canvas(
        modifier.height(fontSize * (g.WORD_H / 1000f)).aspectRatio(g.WORD_W / g.WORD_H)
            .semantics { contentDescription = "Tthoron AI" },
    ) {
        val k = size.width / g.WORD_W
        scale(k, pivot = Offset.Zero) {
            drawRoundRect(
                TthoronBrand.Accent,
                topLeft = Offset(g.BADGE_X, g.BADGE_Y),
                size = Size(g.BADGE_W, g.BADGE_H),
                cornerRadius = CornerRadius(g.BADGE_R),
            )
            translate(top = g.TEXT_DY) {
                drawPath(BrandPaths.letters, ink)
                drawPath(BrandPaths.badgeText, TthoronBrand.Night)
            }
        }
        spark(Offset(g.SPARK_X * k, g.SPARK_Y * k), g.SPARK_SIZE * k, TthoronBrand.Accent, twinkle)
    }
}
