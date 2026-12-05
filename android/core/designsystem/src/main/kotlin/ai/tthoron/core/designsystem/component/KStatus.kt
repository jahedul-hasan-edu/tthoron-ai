package ai.tthoron.core.designsystem.component

import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.CloudOff
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp

/** Thin warning strip shown under the top bar while offline (04 §9.19). */
@Composable
fun KOfflineBanner(text: String, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
        modifier = modifier
            .fillMaxWidth()
            .background(colors.warning.copy(alpha = if (colors.isDark) 0.22f else 0.16f))
            .padding(horizontal = KSpacing.gutter, vertical = KSpacing.xs)
            .semantics { liveRegion = LiveRegionMode.Polite },
    ) {
        Icon(Icons.Rounded.CloudOff, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(16.dp))
        Spacer(Modifier.size(KSpacing.sm))
        Text(text, style = MaterialTheme.typography.labelMedium, color = colors.onBackground)
    }
}

/** Full-screen blocker (force update, maintenance): illustration, message, one primary action. */
@Composable
fun KBlockerScreen(
    icon: ImageVector,
    title: String,
    body: String,
    actionLabel: String,
    onAction: () -> Unit,
    loading: Boolean = false,
    accent: Color = KTheme.colors.onBackground,
) {
    val colors = KTheme.colors
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.fillMaxSize().background(colors.background).statusBarsPadding().navigationBarsPadding().padding(KSpacing.xxl),
    ) {
        Spacer(Modifier.weight(1f))
        Box(Modifier.size(120.dp).background(colors.surfaceVariant, CircleShape), contentAlignment = Alignment.Center) {
            Icon(icon, contentDescription = null, tint = accent, modifier = Modifier.size(52.dp))
        }
        Spacer(Modifier.height(KSpacing.xxl))
        Text(title, style = MaterialTheme.typography.headlineSmall, color = colors.onBackground, textAlign = TextAlign.Center)
        Spacer(Modifier.height(KSpacing.sm))
        Text(body, style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant, textAlign = TextAlign.Center,
            modifier = Modifier.widthIn(max = 340.dp))
        Spacer(Modifier.weight(1f))
        KPrimaryButton(actionLabel, onClick = onAction, loading = loading, modifier = Modifier.fillMaxWidth())
    }
}
