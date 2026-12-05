package ai.tthoron.core.designsystem.component

import ai.tthoron.core.designsystem.R
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** Empty-chat suggestion (04 §7.9): icon, bold title, muted hint. */
@Composable
fun KSuggestionChip(
    title: String,
    hint: String,
    icon: ImageVector,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KTheme.colors
    Column(
        verticalArrangement = Arrangement.spacedBy(KSpacing.xs),
        modifier = modifier
            .clip(RoundedCornerShape(16.dp))
            .border(1.dp, colors.outline, RoundedCornerShape(16.dp))
            .clickable(onClick = onClick)
            .padding(KSpacing.md),
    ) {
        Icon(icon, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
        Text(title, style = MaterialTheme.typography.labelLarge, color = colors.onBackground, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(hint, style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** Credits balance pill (drawer footer, account). Turns warning-colored when low. */
@Composable
fun KCreditsPill(
    amount: String,
    low: Boolean,
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
) {
    val colors = KTheme.colors
    val tint = if (low) colors.warning else colors.onBackground
    val cd = stringResource(R.string.ds_credits_cd, amount)
    Surface(
        shape = KShapes.pill,
        color = colors.surfaceContainerHigh,
        modifier = modifier
            .clip(KShapes.pill)
            .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
            .semantics(mergeDescendants = true) { contentDescription = cd },
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp)) {
            Icon(KIcons.Credits, contentDescription = null, tint = tint, modifier = Modifier.size(16.dp))
            Spacer(Modifier.width(KSpacing.xs))
            Text(amount, style = MaterialTheme.typography.labelMedium, color = tint)
        }
    }
}

/** "~4 credits" hint shown next to Send for paid actions (04 §7.2). */
@Composable
fun KCostChip(text: String, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier.padding(horizontal = KSpacing.xs),
    ) {
        Icon(KIcons.Credits, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(14.dp))
        Spacer(Modifier.width(2.dp))
        Text(text, style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant)
    }
}
