package ai.tthoron.core.designsystem.component

import ai.tthoron.core.designsystem.R
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import android.view.HapticFeedbackConstants
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.togetherWith
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth

private enum class TrailingAction { Mic, Send, Stop }

/**
 * The chat composer (04 §7.2): floating pill with attach, auto-growing field (max 6 lines),
 * and a trailing button that morphs Mic → Send → Stop.
 */
@Composable
fun KComposer(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    isGenerating: Boolean,
    onSend: () -> Unit,
    onStop: () -> Unit,
    onAttach: () -> Unit,
    onVoice: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    costHint: String? = null,
    helperText: String? = null,
) {
    val colors = KTheme.colors
    val view = LocalView.current
    val action = when {
        isGenerating -> TrailingAction.Stop
        value.isNotBlank() -> TrailingAction.Send
        else -> TrailingAction.Mic
    }

    Column(modifier) {
        if (helperText != null) {
            Text(
                text = helperText,
                style = MaterialTheme.typography.bodySmall,
                color = colors.onSurfaceVariant,
                modifier = Modifier.padding(start = KSpacing.lg, bottom = KSpacing.xs),
            )
        }
        Surface(
            shape = RoundedCornerShape(26.dp),
            color = colors.surfaceVariant,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(
                verticalAlignment = Alignment.Bottom,
                modifier = Modifier.padding(horizontal = KSpacing.xs, vertical = KSpacing.xxs),
            ) {
                IconButton(onClick = onAttach, enabled = enabled) {
                    Icon(KIcons.Attach, contentDescription = stringResource(R.string.ds_attach), tint = colors.onBackground)
                }
                BasicTextField(
                    value = value,
                    onValueChange = onValueChange,
                    enabled = enabled,
                    maxLines = 6,
                    textStyle = MaterialTheme.typography.bodyLarge.copy(color = colors.onBackground),
                    cursorBrush = SolidColor(colors.onBackground),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                    modifier = Modifier
                        .weight(1f)
                        .padding(vertical = 13.dp),
                    decorationBox = { inner ->
                        Box {
                            if (value.isEmpty()) {
                                Text(placeholder, style = MaterialTheme.typography.bodyLarge, color = colors.onSurfaceVariant)
                            }
                            inner()
                        }
                    },
                )
                if (costHint != null && action == TrailingAction.Send) {
                    KCostChip(costHint, Modifier.align(Alignment.CenterVertically))
                }
                AnimatedContent(
                    targetState = action,
                    transitionSpec = { (fadeIn(tween(100)) + scaleIn(tween(100), 0.8f)) togetherWith fadeOut(tween(100)) },
                    label = "composer-trailing",
                ) { target ->
                    when (target) {
                        TrailingAction.Mic -> IconButton(onClick = onVoice, enabled = enabled) {
                            Icon(KIcons.Mic, contentDescription = stringResource(R.string.ds_voice_input), tint = colors.onBackground)
                        }
                        TrailingAction.Send -> CircleAction(
                            icon = KIcons.Send,
                            contentDescription = stringResource(R.string.ds_send),
                            enabled = enabled,
                            onClick = {
                                view.performHapticFeedback(HapticFeedbackConstants.KEYBOARD_TAP)
                                onSend()
                            },
                        )
                        TrailingAction.Stop -> CircleAction(
                            icon = KIcons.Stop,
                            contentDescription = stringResource(R.string.ds_stop),
                            enabled = true,
                            onClick = onStop,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun CircleAction(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    contentDescription: String,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val colors = KTheme.colors
    IconButton(onClick = onClick, enabled = enabled) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier
                .size(36.dp)
                .clip(CircleShape)
                .background(if (enabled) colors.inverse else colors.disabled),
        ) {
            Icon(icon, contentDescription = contentDescription, tint = colors.onInverse, modifier = Modifier.size(20.dp))
        }
    }
}
