package ai.tthoron.core.designsystem.component

import ai.tthoron.core.designsystem.R
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import android.view.HapticFeedbackConstants
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

/** One user-menu entry for [KUserMessage]'s long-press menu. */
data class KMenuAction(val label: String, val icon: ImageVector, val onClick: () -> Unit)

/** Right-aligned user bubble (04 §7.3), max 80% width, long-press menu. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun KUserMessage(
    text: String,
    menu: List<KMenuAction>,
    modifier: Modifier = Modifier,
) {
    val colors = KTheme.colors
    val view = LocalView.current
    var menuOpen by remember { mutableStateOf(false) }
    BoxWithConstraints(modifier.fillMaxWidth(), contentAlignment = Alignment.CenterEnd) {
        val bubbleMax = maxWidth * 0.8f
        Box {
            Surface(
                shape = KShapes.userBubble,
                color = colors.surfaceVariant,
                modifier = Modifier
                    .widthIn(max = bubbleMax)
                    .clip(KShapes.userBubble)
                    .combinedClickable(
                        onClick = {},
                        onLongClick = {
                            view.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS)
                            menuOpen = true
                        },
                    ),
            ) {
                Text(
                    text = text,
                    style = MaterialTheme.typography.bodyLarge,
                    color = colors.onBackground,
                    modifier = Modifier.padding(horizontal = KSpacing.lg, vertical = 10.dp),
                )
            }
            DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                menu.forEach { item ->
                    DropdownMenuItem(
                        text = { Text(item.label) },
                        leadingIcon = { Icon(item.icon, contentDescription = null) },
                        onClick = {
                            menuOpen = false
                            item.onClick()
                        },
                    )
                }
            }
        }
    }
}

/** Pulsing dot shown at the end of a streaming reply (04 §6). */
@Composable
fun KTypingIndicator(modifier: Modifier = Modifier) {
    val transition = rememberInfiniteTransition(label = "typing")
    val pulse by transition.animateFloat(
        initialValue = 0.55f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(tween(600), RepeatMode.Reverse),
        label = "pulse",
    )
    val cd = stringResource(R.string.ds_generating)
    Box(
        modifier
            .padding(vertical = 6.dp)
            .size(12.dp)
            .scale(pulse)
            .alpha(pulse)
            .clip(CircleShape)
            .background(KTheme.colors.onBackground)
            .semantics { contentDescription = cd },
    )
}

/** Icon action row under a finished AI reply (04 §7.3). */
@Composable
fun KMessageActions(
    feedback: Boolean?,
    onCopy: () -> Unit,
    onFeedback: (Boolean) -> Unit,
    onRegenerate: (() -> Unit)?,
    onShare: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KTheme.colors
    val view = LocalView.current
    var copied by remember { mutableStateOf(false) }
    LaunchedEffect(copied) {
        if (copied) {
            delay(1_500)
            copied = false
        }
    }
    Row(modifier.offset(x = (-12).dp)) {
        IconButton(onClick = {
            onCopy()
            view.performHapticFeedback(HapticFeedbackConstants.KEYBOARD_TAP)
            copied = true
        }) {
            AnimatedContent(copied, label = "copy") { done ->
                Icon(
                    if (done) KIcons.Check else KIcons.Copy,
                    contentDescription = stringResource(if (done) R.string.ds_copied else R.string.ds_copy),
                    tint = colors.onSurfaceVariant,
                    modifier = Modifier.size(20.dp),
                )
            }
        }
        if (feedback != false) {
            SmallAction(
                if (feedback == true) KIcons.ThumbUpFilled else KIcons.ThumbUp,
                stringResource(R.string.ds_good_response),
            ) { onFeedback(true) }
        }
        if (feedback != true) {
            SmallAction(
                if (feedback == false) KIcons.ThumbDownFilled else KIcons.ThumbDown,
                stringResource(R.string.ds_bad_response),
            ) { onFeedback(false) }
        }
        if (onRegenerate != null) {
            SmallAction(KIcons.Regenerate, stringResource(R.string.ds_regenerate), onRegenerate)
        }
        SmallAction(KIcons.Share, stringResource(R.string.ds_share), onShare)
    }
}

@Composable
private fun SmallAction(icon: ImageVector, contentDescription: String, onClick: () -> Unit) {
    IconButton(onClick = onClick) {
        Icon(icon, contentDescription = contentDescription, tint = KTheme.colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
    }
}

/** Circular "jump to latest" button (04 §7.3). */
@Composable
fun KScrollToBottomButton(onClick: () -> Unit, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = colors.surface,
        border = androidx.compose.foundation.BorderStroke(1.dp, colors.outline),
        shadowElevation = 2.dp,
        modifier = modifier.size(36.dp),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(KIcons.ScrollDown, contentDescription = stringResource(R.string.ds_scroll_to_bottom), tint = colors.onBackground, modifier = Modifier.size(20.dp))
        }
    }
}
