package ai.tthoron.feature.thread

import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.model.ChatModel
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.AssistChip
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

/** Model picker (04 §9.6). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ModelPickerSheet(
    models: List<ChatModel>,
    selectedId: String?,
    onSelect: (String) -> Unit,
    onUpgrade: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = KTheme.colors
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        shape = KShapes.sheet,
        containerColor = colors.surface,
    ) {
        Column(Modifier.navigationBarsPadding().padding(bottom = KSpacing.lg)) {
            Text(
                stringResource(R.string.thread_models_title),
                style = MaterialTheme.typography.titleMedium,
                color = colors.onBackground,
                modifier = Modifier.padding(horizontal = KSpacing.xxl, vertical = KSpacing.sm),
            )
            models.forEach { model ->
                val isSelected = model.id == selectedId
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = KSpacing.sm)
                        .clip(KShapes.medium)
                        .clickable(role = Role.RadioButton) { if (model.locked) onUpgrade() else onSelect(model.id) }
                        .semantics { selected = isSelected }
                        .heightIn(min = 72.dp)
                        .padding(horizontal = KSpacing.lg, vertical = KSpacing.sm),
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(model.name, style = MaterialTheme.typography.titleSmall, color = colors.onBackground)
                        Text(model.description, style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                        Text(
                            stringResource(R.string.thread_model_cost, model.creditsPerMessage),
                            style = MaterialTheme.typography.labelSmall,
                            color = colors.onSurfaceVariant,
                            modifier = Modifier.padding(top = 2.dp),
                        )
                    }
                    when {
                        model.locked -> AssistChip(
                            onClick = onUpgrade,
                            label = { Text(stringResource(R.string.thread_upgrade)) },
                            leadingIcon = { Icon(KIcons.Lock, contentDescription = null, modifier = Modifier.size(16.dp)) },
                        )
                        isSelected -> Icon(KIcons.Check, contentDescription = null, tint = colors.onBackground)
                    }
                }
            }
        }
    }
}
