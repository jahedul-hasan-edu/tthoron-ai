package ai.tthoron.core.designsystem.brand

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.EaseInOut
import androidx.compose.animation.core.EaseOut
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.dp

/**
 * The launch splash ("Stacked lockup" design): twinkling spark mark, the wordmark rising in,
 * and a sweeping load bar. Always on the night background, whatever the app theme.
 * Animations stop when the user has turned animations off.
 */
@Composable
fun TthoronSplash(modifier: Modifier = Modifier) {
    val still = rememberReducedMotion()
    val density = LocalDensity.current

    // Wordmark: fade in and rise 14dp, 0.8 s ease-out after 0.5 s.
    val rise = remember { Animatable(if (still) 1f else 0f) }
    LaunchedEffect(Unit) {
        if (!still) rise.animateTo(1f, tween(800, delayMillis = 500, easing = EaseOut))
    }

    Column(
        modifier.fillMaxSize().background(TthoronBrand.Night).navigationBarsPadding()
            .padding(start = 24.dp, end = 24.dp, bottom = 56.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Column(
            Modifier.weight(1f),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(40.dp, Alignment.CenterVertically),
        ) {
            TthoronMark(size = 150.dp, animate = true)
            TthoronWordmark(
                fontSize = 46.dp,
                animate = true,
                modifier = Modifier.graphicsLayer {
                    alpha = rise.value
                    translationY = with(density) { 14.dp.toPx() } * (1f - rise.value)
                },
            )
        }
        LoadBar(still)
    }
}

/** 120×3dp track; a 40% amber segment sweeps across, 1.6 s ease-in-out, repeating. */
@Composable
private fun LoadBar(still: Boolean) {
    val shape = RoundedCornerShape(2.dp)
    val sweep = if (still) {
        null
    } else {
        rememberInfiniteTransition(label = "load").animateFloat(
            initialValue = -1f,
            targetValue = 2.5f,
            animationSpec = infiniteRepeatable(tween(1600, easing = EaseInOut), RepeatMode.Restart),
            label = "load",
        )
    }
    Box(Modifier.size(120.dp, 3.dp).clip(shape).background(TthoronBrand.Track)) {
        Box(
            Modifier.fillMaxWidth(0.4f).fillMaxHeight()
                .graphicsLayer { translationX = size.width * (sweep?.value ?: 0f) }
                .background(TthoronBrand.Accent, shape),
        )
    }
}
