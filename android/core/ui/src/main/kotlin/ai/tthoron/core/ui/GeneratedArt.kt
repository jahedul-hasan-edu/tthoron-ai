package ai.tthoron.core.ui

import ai.tthoron.core.designsystem.theme.KTheme
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import kotlin.random.Random

/**
 * Deterministic abstract artwork for a seed. Stands in for generated images until the
 * backend returns real image URLs (then swap for an AsyncImage).
 */
@Composable
fun GeneratedArt(seed: Long, modifier: Modifier = Modifier) {
    val palette = remember(seed) {
        val r = Random(seed)
        List(4) { Color.hsv(r.nextFloat() * 360f, 0.35f + r.nextFloat() * 0.4f, 0.55f + r.nextFloat() * 0.4f) }
    }
    val blobs = remember(seed) {
        val r = Random(seed xor 0x5DEECE66DL)
        List(5) { Triple(r.nextFloat(), r.nextFloat(), 0.25f + r.nextFloat() * 0.45f) }
    }
    Canvas(modifier) {
        drawRect(Brush.linearGradient(listOf(palette[0], palette[1]), Offset.Zero, Offset(size.width, size.height)))
        blobs.forEachIndexed { i, (x, y, rad) ->
            val c = palette[(i + 2) % palette.size]
            val center = Offset(x * size.width, y * size.height)
            drawCircle(Brush.radialGradient(listOf(c.copy(alpha = 0.85f), c.copy(alpha = 0f)), center, rad * size.minDimension), rad * size.minDimension, center)
        }
    }
}

/** Shimmering placeholder for content that is still loading or generating. */
@Composable
fun Shimmer(modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    val t = rememberInfiniteTransition(label = "shimmer")
    val p by t.animateFloat(0f, 1f, infiniteRepeatable(tween(1_100, easing = LinearEasing), RepeatMode.Reverse), label = "shimmer-p")
    Box(modifier.background(lerp(colors.surfaceVariant, colors.surfaceContainerHigh, p)))
}
