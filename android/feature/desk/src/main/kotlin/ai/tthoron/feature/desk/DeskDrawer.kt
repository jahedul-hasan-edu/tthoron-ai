package ai.tthoron.feature.desk

import ai.tthoron.core.designsystem.component.KCreditsPill
import ai.tthoron.core.designsystem.component.KSectionHeader
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.model.Conversation
import android.view.HapticFeedbackConstants
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalDrawerSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import java.text.NumberFormat

enum class ExploreDestination { Images, Docs, Lens, Agents, Library, Workspaces }

/** Side drawer (04 §9.8): search, explore, grouped history, account footer. */
@Composable
fun DeskDrawerSheet(
    selectedConversationId: String?,
    onNewChat: () -> Unit,
    onOpenConversation: (String) -> Unit,
    onExplore: (ExploreDestination) -> Unit,
    onOpenAccount: () -> Unit,
    onConversationDeleted: (String) -> Unit,
    modifier: Modifier = Modifier,
    viewModel: DeskViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    var renaming by remember { mutableStateOf<Conversation?>(null) }
    var deleting by remember { mutableStateOf<Conversation?>(null) }

    ModalDrawerSheet(
        drawerContainerColor = colors.surface,
        drawerShape = androidx.compose.foundation.shape.RoundedCornerShape(topEnd = 20.dp, bottomEnd = 20.dp),
        windowInsets = androidx.compose.foundation.layout.WindowInsets(0),
        modifier = modifier.fillMaxWidth(0.85f).widthIn(max = 320.dp),
    ) {
        Column(Modifier.fillMaxHeight().statusBarsPadding().navigationBarsPadding()) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.padding(start = KSpacing.md, end = KSpacing.xs, top = KSpacing.sm, bottom = KSpacing.sm),
            ) {
                SearchField(state.query, viewModel::onQueryChange, Modifier.weight(1f))
                IconButton(onClick = onNewChat) {
                    Icon(KIcons.NewChat, contentDescription = stringResource(R.string.desk_new_chat), tint = colors.onBackground)
                }
            }

            LazyColumn(Modifier.weight(1f), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = KSpacing.sm)) {
                if (state.query.isBlank()) {
                    item { ExploreRow(KIcons.Image, stringResource(R.string.desk_images)) { onExplore(ExploreDestination.Images) } }
                    item { ExploreRow(KIcons.Docs, stringResource(R.string.desk_docs)) { onExplore(ExploreDestination.Docs) } }
                    item { ExploreRow(KIcons.Lens, stringResource(R.string.desk_lens)) { onExplore(ExploreDestination.Lens) } }
                    item { ExploreRow(KIcons.Agents, stringResource(R.string.desk_agents)) { onExplore(ExploreDestination.Agents) } }
                    item { ExploreRow(KIcons.Library, stringResource(R.string.desk_library)) { onExplore(ExploreDestination.Library) } }
                    item { ExploreRow(KIcons.Workspace, stringResource(R.string.desk_workspaces)) { onExplore(ExploreDestination.Workspaces) } }
                    item { HorizontalDivider(color = colors.outline, modifier = Modifier.padding(vertical = KSpacing.sm, horizontal = KSpacing.sm)) }
                }
                if (state.isEmpty && state.query.isNotBlank()) {
                    item {
                        Text(
                            stringResource(R.string.desk_no_results),
                            style = MaterialTheme.typography.bodyMedium,
                            color = colors.onSurfaceVariant,
                            modifier = Modifier.padding(KSpacing.lg),
                        )
                    }
                }
                state.groups.forEach { (group, chats) ->
                    item(key = "h-$group") { KSectionHeader(stringResource(group.label()), Modifier.padding(top = KSpacing.sm)) }
                    items(chats, key = { it.id }) { chat ->
                        ChatRow(
                            title = chat.title,
                            selected = chat.id == selectedConversationId,
                            onClick = { onOpenConversation(chat.id) },
                            onRename = { renaming = chat },
                            onDelete = { deleting = chat },
                            modifier = Modifier.animateItem(),
                        )
                    }
                }
            }

            HorizontalDivider(color = colors.outline)
            AccountFooter(
                name = state.account?.name.orEmpty(),
                credits = state.account?.credits ?: 0,
                onClick = onOpenAccount,
            )
        }
    }

    renaming?.let { chat ->
        RenameDialog(
            initial = chat.title,
            onDismiss = { renaming = null },
            onSave = {
                viewModel.rename(chat.id, it)
                renaming = null
            },
        )
    }
    deleting?.let { chat ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.desk_delete_title)) },
            text = { Text(stringResource(R.string.desk_delete_body, chat.title)) },
            confirmButton = {
                TextButton(onClick = {
                    viewModel.delete(chat.id)
                    onConversationDeleted(chat.id)
                    deleting = null
                }) { Text(stringResource(R.string.desk_delete), color = colors.danger) }
            },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text(stringResource(R.string.desk_cancel), color = colors.onBackground) } },
        )
    }
}

private fun ChatGroup.label(): Int = when (this) {
    ChatGroup.Pinned -> R.string.desk_group_pinned
    ChatGroup.Today -> R.string.desk_group_today
    ChatGroup.Yesterday -> R.string.desk_group_yesterday
    ChatGroup.Previous7Days -> R.string.desk_group_week
    ChatGroup.Older -> R.string.desk_group_older
}

@Composable
private fun SearchField(value: String, onValueChange: (String) -> Unit, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    Surface(shape = KShapes.pill, color = colors.surfaceVariant, modifier = modifier.heightIn(min = 44.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = KSpacing.md)) {
            Icon(KIcons.Search, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
            Spacer(Modifier.width(KSpacing.sm))
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = true,
                textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.onBackground),
                cursorBrush = SolidColor(colors.onBackground),
                modifier = Modifier.weight(1f).padding(vertical = 12.dp),
                decorationBox = { inner ->
                    Box {
                        if (value.isEmpty()) Text(stringResource(R.string.desk_search), style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
                        inner()
                    }
                },
            )
            if (value.isNotEmpty()) {
                IconButton(onClick = { onValueChange("") }, modifier = Modifier.size(32.dp)) {
                    Icon(KIcons.Close, contentDescription = stringResource(R.string.desk_clear_search), tint = colors.onSurfaceVariant, modifier = Modifier.size(18.dp))
                }
            }
        }
    }
}

@Composable
private fun ExploreRow(icon: ImageVector, label: String, onClick: () -> Unit) {
    val colors = KTheme.colors
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(KSpacing.md),
        modifier = Modifier
            .fillMaxWidth()
            .clip(KShapes.medium)
            .clickable(onClick = onClick)
            .heightIn(min = 48.dp)
            .padding(horizontal = KSpacing.sm),
    ) {
        Icon(icon, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(22.dp))
        Text(label, style = MaterialTheme.typography.bodyMedium, color = colors.onBackground)
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ChatRow(
    title: String,
    selected: Boolean,
    onClick: () -> Unit,
    onRename: () -> Unit,
    onDelete: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = KTheme.colors
    val view = LocalView.current
    var menu by remember { mutableStateOf(false) }
    Box(modifier) {
        Text(
            text = title,
            style = MaterialTheme.typography.bodyMedium,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier
                .fillMaxWidth()
                .clip(KShapes.medium)
                .background(if (selected) colors.surfaceContainerHigh else colors.surface)
                .combinedClickable(
                    onClick = onClick,
                    onLongClick = {
                        view.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS)
                        menu = true
                    },
                )
                .padding(horizontal = KSpacing.sm, vertical = 13.dp),
        )
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            DropdownMenuItem(
                text = { Text(stringResource(R.string.desk_rename)) },
                leadingIcon = { Icon(KIcons.Rename, contentDescription = null) },
                onClick = { menu = false; onRename() },
            )
            DropdownMenuItem(
                text = { Text(stringResource(R.string.desk_delete), color = colors.danger) },
                leadingIcon = { Icon(KIcons.Delete, contentDescription = null, tint = colors.danger) },
                onClick = { menu = false; onDelete() },
            )
        }
    }
}

@Composable
private fun AccountFooter(name: String, credits: Long, onClick: () -> Unit) {
    val colors = KTheme.colors
    val amount = remember(credits) { NumberFormat.getIntegerInstance().format(credits) }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClickLabel = stringResource(R.string.desk_open_account), onClick = onClick)
            .padding(horizontal = KSpacing.lg, vertical = KSpacing.md),
    ) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier.size(32.dp).clip(CircleShape).background(colors.primary),
        ) {
            Text(name.take(1).uppercase(), style = MaterialTheme.typography.labelLarge, color = colors.onPrimary)
        }
        Spacer(Modifier.width(KSpacing.md))
        Text(name, style = MaterialTheme.typography.titleSmall, color = colors.onBackground, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
        KCreditsPill(amount = amount, low = credits < 100)
    }
}

@Composable
private fun RenameDialog(initial: String, onDismiss: () -> Unit, onSave: (String) -> Unit) {
    var text by remember { mutableStateOf(initial) }
    val colors = KTheme.colors
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.desk_rename_title)) },
        text = { OutlinedTextField(value = text, onValueChange = { text = it }, singleLine = true, shape = KShapes.medium) },
        confirmButton = { TextButton(onClick = { onSave(text) }, enabled = text.isNotBlank()) { Text(stringResource(R.string.desk_save), color = colors.onBackground) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.desk_cancel), color = colors.onSurfaceVariant) } },
    )
}
