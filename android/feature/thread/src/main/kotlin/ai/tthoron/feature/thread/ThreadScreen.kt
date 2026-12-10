package ai.tthoron.feature.thread

import ai.tthoron.core.designsystem.component.KComposer
import ai.tthoron.core.designsystem.component.KInlineError
import ai.tthoron.core.designsystem.component.KMenuAction
import ai.tthoron.core.designsystem.component.KMessageActions
import ai.tthoron.core.designsystem.component.KScrollToBottomButton
import ai.tthoron.core.designsystem.component.KSuggestionChip
import ai.tthoron.core.designsystem.component.KTopBar
import ai.tthoron.core.designsystem.component.KTypingIndicator
import ai.tthoron.core.designsystem.component.KUserMessage
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.designsystem.brand.TthoronMark
import ai.tthoron.core.model.ChatMessage
import ai.tthoron.core.model.MessageStatus
import ai.tthoron.core.model.Role
import ai.tthoron.core.ui.MarkdownText
import android.content.Intent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch

@Composable
internal fun ThreadRouteScreen(
    onOpenDrawer: () -> Unit,
    onNewChat: () -> Unit,
    onComingSoon: () -> Unit,
    viewModel: ThreadViewModel = hiltViewModel(),
) {
    val state by viewModel.uiState.collectAsStateWithLifecycle()
    ThreadScreen(
        state = state,
        onOpenDrawer = onOpenDrawer,
        onNewChat = onNewChat,
        onDraftChange = viewModel::onDraftChange,
        onSend = { viewModel.send() },
        onSendSuggestion = viewModel::send,
        onStop = viewModel::stop,
        onRegenerate = viewModel::regenerate,
        onEdit = viewModel::edit,
        onFeedback = viewModel::setFeedback,
        onSelectModel = viewModel::selectModel,
        onDelete = { viewModel.deleteConversation(onNewChat) },
        onComingSoon = onComingSoon,
    )
}

@Composable
internal fun ThreadScreen(
    state: ThreadUiState,
    onOpenDrawer: () -> Unit,
    onNewChat: () -> Unit,
    onDraftChange: (String) -> Unit,
    onSend: () -> Unit,
    onSendSuggestion: (String) -> Unit,
    onStop: () -> Unit,
    onRegenerate: () -> Unit,
    onEdit: (ChatMessage) -> Unit,
    onFeedback: (String, Boolean) -> Unit,
    onSelectModel: (String) -> Unit,
    onDelete: () -> Unit,
    onComingSoon: () -> Unit,
) {
    val colors = KTheme.colors
    val listState = rememberLazyListState()
    val scope = rememberCoroutineScope()
    var showModels by rememberSaveable { mutableStateOf(false) }
    var showAttach by remember { mutableStateOf(false) }
    var attachments by remember { mutableStateOf(emptyList<Attachment>()) }
    var showMenu by remember { mutableStateOf(false) }
    var confirmDelete by rememberSaveable { mutableStateOf(false) }

    // reverseLayout: item 0 is the newest message, so the list stays pinned to the bottom while streaming.
    val notAtBottom by remember { derivedStateOf { listState.canScrollBackward } }
    val contentUnderTopBar by remember { derivedStateOf { listState.canScrollForward } }

    LaunchedEffect(state.messages.size) {
        if (state.messages.isNotEmpty()) listState.animateScrollToItem(0)
    }

    Column(
        Modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        KTopBar(
            scrolled = !state.isEmpty && contentUnderTopBar,
            navigation = {
                IconButton(onClick = onOpenDrawer) {
                    Icon(KIcons.Menu, contentDescription = stringResource(R.string.thread_open_menu), tint = colors.onBackground)
                }
            },
            actions = {
                if (state.conversationId != null) {
                    Box {
                        IconButton(onClick = { showMenu = true }) {
                            Icon(KIcons.More, contentDescription = stringResource(R.string.thread_more), tint = colors.onBackground)
                        }
                        DropdownMenu(expanded = showMenu, onDismissRequest = { showMenu = false }) {
                            DropdownMenuItem(
                                text = { Text(stringResource(R.string.thread_delete_chat), color = colors.danger) },
                                leadingIcon = { Icon(KIcons.Delete, contentDescription = null, tint = colors.danger) },
                                onClick = {
                                    showMenu = false
                                    confirmDelete = true
                                },
                            )
                        }
                    }
                }
                IconButton(onClick = onNewChat, enabled = !state.isEmpty) {
                    Icon(KIcons.NewChat, contentDescription = stringResource(R.string.thread_new_chat), tint = colors.onBackground)
                }
            },
        ) {
            ModelTitle(name = state.model?.name.orEmpty(), onClick = { showModels = true })
        }
        androidx.compose.animation.AnimatedVisibility(visible = state.offline) {
            ai.tthoron.core.designsystem.component.KOfflineBanner(stringResource(R.string.thread_offline))
        }

        Box(Modifier.weight(1f).fillMaxWidth()) {
            if (state.isEmpty) {
                EmptyChat(onSuggestion = onSendSuggestion, modifier = Modifier.fillMaxSize())
            } else {
                LazyColumn(
                    state = listState,
                    reverseLayout = true,
                    contentPadding = PaddingValues(horizontal = KSpacing.gutter, vertical = KSpacing.lg),
                    verticalArrangement = Arrangement.spacedBy(KSpacing.xxl, Alignment.Bottom),
                    modifier = Modifier.fillMaxSize(),
                ) {
                    val reversed = state.messages.asReversed()
                    items(reversed, key = { it.id }) { message ->
                        val isLatestReply = message.id == state.messages.lastOrNull()?.id
                        MessageItem(
                            message = message,
                            feedback = state.feedback[message.id],
                            canRegenerate = isLatestReply && !state.isGenerating,
                            onRegenerate = onRegenerate,
                            onEdit = onEdit,
                            onFeedback = onFeedback,
                            modifier = Modifier
                                .fillMaxWidth()
                                .widthIn(max = KSpacing.readingWidth)
                                .animateItem(),
                        )
                    }
                }
                androidx.compose.animation.AnimatedVisibility(
                    visible = notAtBottom,
                    enter = fadeIn(),
                    exit = fadeOut(),
                    modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = KSpacing.sm),
                ) {
                    KScrollToBottomButton(onClick = { scope.launch { listState.animateScrollToItem(0) } })
                }
            }
        }

        if (attachments.isNotEmpty()) {
            AttachmentChips(attachments, onRemove = { attachments = attachments - it }, modifier = Modifier.padding(top = KSpacing.xs))
        }
        KComposer(
            value = state.draft,
            onValueChange = onDraftChange,
            placeholder = stringResource(R.string.thread_placeholder),
            isGenerating = state.isGenerating,
            onSend = {
                // Until upload exists, attachments travel as header lines so the reply can refer to them.
                if (attachments.isNotEmpty()) {
                    onDraftChange(attachments.joinToString("\n", postfix = "\n\n") { "Attached: ${it.name}" } + state.draft)
                    attachments = emptyList()
                }
                onSend()
            },
            onStop = onStop,
            onAttach = { showAttach = true },
            onVoice = onComingSoon,
            costHint = state.model?.creditsPerMessage?.takeIf { it > 1 }?.let { stringResource(R.string.thread_cost_hint, it) },
            // Offline: keep typing allowed so the draft survives, but block sending.
            enabled = !state.offline,
            helperText = if (state.offline) stringResource(R.string.thread_offline_hint) else null,
            modifier = Modifier
                .windowInsetsPadding(WindowInsets.ime.union(WindowInsets.navigationBars))
                .padding(start = KSpacing.md, end = KSpacing.md, bottom = KSpacing.sm, top = KSpacing.xs),
        )
    }

    if (showAttach) {
        AttachSheet(
            onPicked = {
                attachments = (attachments + it).distinctBy { a -> a.uri ?: a.name }
                showAttach = false
            },
            onDismiss = { showAttach = false },
        )
    }

    if (showModels) {
        ModelPickerSheet(
            models = state.models,
            selectedId = state.model?.id,
            onSelect = {
                onSelectModel(it)
                showModels = false
            },
            onUpgrade = {
                showModels = false
                onComingSoon()
            },
            onDismiss = { showModels = false },
        )
    }

    if (confirmDelete) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text(stringResource(R.string.thread_delete_title)) },
            text = { Text(stringResource(R.string.thread_delete_body)) },
            confirmButton = {
                TextButton(onClick = {
                    confirmDelete = false
                    onDelete()
                }) { Text(stringResource(R.string.thread_delete), color = colors.danger) }
            },
            dismissButton = {
                TextButton(onClick = { confirmDelete = false }) { Text(stringResource(R.string.thread_cancel), color = colors.onBackground) }
            },
        )
    }
}

@Composable
private fun ModelTitle(name: String, onClick: () -> Unit) {
    val colors = KTheme.colors
    val cd = stringResource(R.string.thread_choose_model, name)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .clip(KShapes.pill)
            .clickable(onClickLabel = cd, onClick = onClick)
            .padding(horizontal = KSpacing.md, vertical = KSpacing.sm),
    ) {
        Text(name, style = MaterialTheme.typography.titleMedium, color = colors.onBackground)
        Icon(KIcons.ExpandMore, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
    }
}

@Composable
private fun MessageItem(
    message: ChatMessage,
    feedback: Boolean?,
    canRegenerate: Boolean,
    onRegenerate: () -> Unit,
    onEdit: (ChatMessage) -> Unit,
    onFeedback: (String, Boolean) -> Unit,
    modifier: Modifier = Modifier,
) {
    val clipboard = LocalClipboardManager.current
    val context = LocalContext.current
    val colors = KTheme.colors

    when (message.role) {
        Role.User -> KUserMessage(
            text = message.text,
            menu = listOf(
                KMenuAction(stringResource(R.string.thread_copy), KIcons.Copy) { clipboard.setText(AnnotatedString(message.text)) },
                KMenuAction(stringResource(R.string.thread_edit), KIcons.Edit) { onEdit(message) },
            ),
            modifier = modifier,
        )
        Role.Assistant -> Column(modifier) {
            when {
                message.status == MessageStatus.Streaming && message.text.isEmpty() -> Text(
                    stringResource(R.string.thread_thinking),
                    style = MaterialTheme.typography.bodyLarge,
                    color = colors.onSurfaceVariant,
                    modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                )
                else -> MarkdownText(message.text)
            }
            when (message.status) {
                MessageStatus.Streaming -> if (message.text.isNotEmpty()) KTypingIndicator()
                MessageStatus.Failed -> KInlineError(
                    message = stringResource(R.string.thread_error),
                    retryLabel = stringResource(R.string.thread_retry),
                    onRetry = onRegenerate,
                    modifier = Modifier.padding(top = KSpacing.sm),
                )
                MessageStatus.Complete, MessageStatus.Stopped -> {
                    if (message.status == MessageStatus.Stopped) {
                        Text(
                            stringResource(R.string.thread_stopped),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.onSurfaceVariant,
                            modifier = Modifier.padding(top = KSpacing.xs),
                        )
                    }
                    if (message.text.isNotEmpty()) {
                        KMessageActions(
                            feedback = feedback,
                            onCopy = { clipboard.setText(AnnotatedString(message.text)) },
                            onFeedback = { onFeedback(message.id, it) },
                            onRegenerate = if (canRegenerate) onRegenerate else null,
                            onShare = {
                                val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, message.text)
                                context.startActivity(Intent.createChooser(send, null))
                            },
                        )
                    }
                }
            }
        }
    }
}

private data class Suggestion(val title: Int, val hint: Int, val prompt: Int, val icon: androidx.compose.ui.graphics.vector.ImageVector)

@Composable
private fun suggestions() = listOf(
    Suggestion(R.string.thread_suggest_image_title, R.string.thread_suggest_image_hint, R.string.thread_suggest_image_prompt, KIcons.Image),
    Suggestion(R.string.thread_suggest_summary_title, R.string.thread_suggest_summary_hint, R.string.thread_suggest_summary_prompt, KIcons.Docs),
    Suggestion(R.string.thread_suggest_write_title, R.string.thread_suggest_write_hint, R.string.thread_suggest_write_prompt, KIcons.Idea),
    Suggestion(R.string.thread_suggest_code_title, R.string.thread_suggest_code_hint, R.string.thread_suggest_code_prompt, KIcons.Code),
)

/** Empty chat (04 §9.4): centered greeting, 2×2 suggestions above the composer. */
@Composable
private fun EmptyChat(onSuggestion: (String) -> Unit, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    Column(modifier.padding(horizontal = KSpacing.gutter)) {
        Column(
            Modifier.weight(1f).fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(KSpacing.lg, Alignment.CenterVertically),
        ) {
            TthoronMark(size = 48.dp)
            Text(
                stringResource(R.string.thread_greeting),
                style = MaterialTheme.typography.displaySmall,
                color = KTheme.colors.onBackground,
                textAlign = TextAlign.Center,
            )
        }
        suggestions().chunked(2).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(KSpacing.sm), modifier = Modifier.fillMaxWidth()) {
                row.forEach { s ->
                    KSuggestionChip(
                        title = stringResource(s.title),
                        hint = stringResource(s.hint),
                        icon = s.icon,
                        onClick = { onSuggestion(context.getString(s.prompt)) },
                        modifier = Modifier.weight(1f),
                    )
                }
            }
            Spacer(Modifier.height(KSpacing.sm))
        }
    }
}
