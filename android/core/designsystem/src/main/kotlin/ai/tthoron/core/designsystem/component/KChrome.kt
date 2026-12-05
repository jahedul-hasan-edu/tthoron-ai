package ai.tthoron.core.designsystem.component

import ai.tthoron.core.designsystem.R
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/**
 * 56 dp top bar (04 §7.1). Transparent at rest; shows a hairline once content scrolls under it.
 * Handles the status-bar inset itself.
 */
@Composable
fun KTopBar(
    modifier: Modifier = Modifier,
    scrolled: Boolean = false,
    navigation: @Composable () -> Unit = {},
    actions: @Composable RowScope.() -> Unit = {},
    title: @Composable () -> Unit,
) {
    val colors = KTheme.colors
    val divider by animateColorAsState(if (scrolled) colors.outline else Color.Transparent, label = "topbar-divider")
    Column(modifier.background(colors.background).statusBarsPadding()) {
        Box(
            Modifier
                .fillMaxWidth()
                .height(56.dp)
                .padding(horizontal = KSpacing.xs),
        ) {
            Row(Modifier.align(Alignment.CenterStart)) { navigation() }
            Box(Modifier.align(Alignment.Center).padding(horizontal = 56.dp)) { title() }
            Row(Modifier.align(Alignment.CenterEnd), content = actions)
        }
        HorizontalDivider(color = divider, thickness = 1.dp)
    }
}

/** Top bar with a back arrow and a plain title, for secondary screens. */
@Composable
fun KBackTopBar(title: String, onBack: () -> Unit, scrolled: Boolean = false) {
    KTopBar(
        scrolled = scrolled,
        navigation = {
            IconButton(onClick = onBack) {
                Icon(KIcons.Back, contentDescription = stringResource(R.string.ds_back), tint = KTheme.colors.onBackground)
            }
        },
    ) {
        Text(title, style = MaterialTheme.typography.titleMedium, color = KTheme.colors.onBackground, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** The one high-emphasis button per screen (04 §7.4). */
@Composable
fun KPrimaryButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    loading: Boolean = false,
) {
    val colors = KTheme.colors
    Button(
        onClick = onClick,
        enabled = enabled && !loading,
        shape = KShapes.pill,
        colors = ButtonDefaults.buttonColors(
            containerColor = colors.inverse,
            contentColor = colors.onInverse,
            disabledContainerColor = colors.inverse.copy(alpha = 0.38f),
            disabledContentColor = colors.onInverse.copy(alpha = 0.7f),
        ),
        modifier = modifier.heightIn(min = 48.dp),
    ) {
        if (loading) {
            CircularProgressIndicator(strokeWidth = 2.dp, color = colors.onInverse, modifier = Modifier.size(18.dp))
        } else {
            Text(text, style = MaterialTheme.typography.labelLarge)
        }
    }
}

/** Rounded group container for settings rows (04 §7.5). */
@Composable
fun KSettingsGroup(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Surface(shape = KShapes.medium, color = KTheme.colors.surfaceVariant, modifier = modifier.fillMaxWidth()) {
        Column(content = content)
    }
}

/** 56 dp settings row: icon, title, optional trailing value / control, chevron when navigable. */
@Composable
fun KSettingsRow(
    icon: ImageVector,
    title: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    value: String? = null,
    destructive: Boolean = false,
    showChevron: Boolean = !destructive,
    trailing: (@Composable () -> Unit)? = null,
) {
    val colors = KTheme.colors
    val tint = if (destructive) colors.danger else colors.onBackground
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(KSpacing.lg),
        modifier = modifier
            .fillMaxWidth()
            .clip(KShapes.medium)
            .clickable(onClick = onClick)
            .heightIn(min = 56.dp)
            .padding(horizontal = KSpacing.lg),
    ) {
        Icon(icon, contentDescription = null, tint = tint, modifier = Modifier.size(22.dp))
        Text(title, style = MaterialTheme.typography.bodyMedium, color = tint, modifier = Modifier.weight(1f))
        if (value != null) {
            Text(value, style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
        }
        trailing?.invoke()
        if (showChevron) {
            Icon(KIcons.ChevronRight, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
        }
    }
}

/** Uppercase-free section header used in lists and the drawer. */
@Composable
fun KSectionHeader(text: String, modifier: Modifier = Modifier) {
    Text(
        text = text,
        style = MaterialTheme.typography.labelMedium,
        color = KTheme.colors.onSurfaceVariant,
        modifier = modifier.padding(horizontal = KSpacing.lg, vertical = KSpacing.sm),
    )
}

/** Inline error line with retry (04 §7.3). */
@Composable
fun KInlineError(message: String, retryLabel: String, onRetry: () -> Unit, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically, modifier = modifier) {
        Icon(KIcons.Error, contentDescription = null, tint = colors.danger, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(KSpacing.sm))
        Text(message, style = MaterialTheme.typography.bodyMedium, color = colors.onBackground)
        Spacer(Modifier.width(KSpacing.sm))
        Text(
            retryLabel,
            style = MaterialTheme.typography.labelLarge,
            color = colors.onBackground,
            modifier = Modifier.clip(KShapes.small).clickable(onClick = onRetry).padding(KSpacing.sm),
        )
    }
}
