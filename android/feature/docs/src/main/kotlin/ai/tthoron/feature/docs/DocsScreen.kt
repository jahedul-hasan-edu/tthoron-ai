package ai.tthoron.feature.docs

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KComposer
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.ChatRepository
import ai.tthoron.core.domain.LibraryRepository
import ai.tthoron.core.navigation.DocsRoute
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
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
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

fun NavGraphBuilder.docsScreen(onBack: () -> Unit, onOpenConversation: (String) -> Unit, onComingSoon: () -> Unit) {
    composable<DocsRoute> { DocsScreen(onBack, onOpenConversation, onComingSoon) }
}

internal data class PickedDoc(val name: String, val sizeBytes: Long)
internal data class DocsUiState(val doc: PickedDoc? = null, val question: String = "")

@HiltViewModel
internal class DocsViewModel @Inject constructor(
    private val chat: ChatRepository,
    private val library: LibraryRepository,
) : ViewModel() {
    private val _state = MutableStateFlow(DocsUiState())
    val state: StateFlow<DocsUiState> = _state

    fun onPicked(doc: PickedDoc) = _state.update { it.copy(doc = doc) }
    fun clear() = _state.update { DocsUiState() }
    fun onQuestion(v: String) = _state.update { it.copy(question = v) }

    /** Starts a chat scoped to the document and hands back its id. */
    fun ask(fallbackQuestion: String, onCreated: (String) -> Unit) {
        val s = _state.value
        val doc = s.doc ?: return
        val question = s.question.trim().ifEmpty { fallbackQuestion }
        viewModelScope.launch {
            library.addFile(doc.name, doc.sizeBytes)
            val text = "Attached: ${doc.name}\n\n$question"
            val id = chat.createConversation(question)
            chat.send(id, text)
            _state.value = DocsUiState()
            onCreated(id)
        }
    }
}

/** Docs (04 §9.10): dashed upload card, then a composer scoped to the picked file. Lens (camera) is not built yet. */
@Composable
internal fun DocsScreen(onBack: () -> Unit, onOpenConversation: (String) -> Unit, onComingSoon: () -> Unit, viewModel: DocsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    val context = LocalContext.current
    val fallback = stringResource(R.string.docs_default_question)
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri: Uri? ->
        if (uri != null) {
            val (name, size) = context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)
                ?.use { c -> if (c.moveToFirst()) (c.getString(0) ?: "Document") to c.getLong(1) else null } ?: ("Document" to 0L)
            viewModel.onPicked(PickedDoc(name, size))
        }
    }

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.docs_title), onBack)
        Column(Modifier.weight(1f).padding(KSpacing.gutter), verticalArrangement = Arrangement.Center) {
            val doc = state.doc
            if (doc == null) {
                val outline = colors.outline
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    modifier = Modifier.fillMaxWidth()
                        .drawBehind {
                            drawRoundRect(outline, style = Stroke(1.5.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(18f, 12f))),
                                cornerRadius = CornerRadius(20.dp.toPx()))
                        }
                        .clickable { picker.launch(arrayOf("application/pdf", "text/*", "application/msword", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")) }
                        .padding(vertical = 48.dp),
                ) {
                    Icon(KIcons.Docs, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(40.dp))
                    Spacer(Modifier.height(KSpacing.md))
                    Text(stringResource(R.string.docs_add), style = MaterialTheme.typography.titleMedium, color = colors.onBackground)
                    Spacer(Modifier.height(KSpacing.xs))
                    Text(stringResource(R.string.docs_types), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                }
            } else {
                Surface(shape = KShapes.medium, color = colors.surfaceVariant, modifier = Modifier.fillMaxWidth()) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = KSpacing.lg, top = KSpacing.xs, bottom = KSpacing.xs)) {
                        Icon(KIcons.Docs, contentDescription = null, tint = colors.onBackground)
                        Spacer(Modifier.size(KSpacing.md))
                        Column(Modifier.weight(1f)) {
                            Text(doc.name, style = MaterialTheme.typography.bodyLarge, color = colors.onBackground, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(formatSize(doc.sizeBytes), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                        }
                        IconButton(onClick = viewModel::clear) {
                            Icon(KIcons.Close, contentDescription = stringResource(R.string.docs_remove), tint = colors.onSurfaceVariant)
                        }
                    }
                }
                Text(stringResource(R.string.docs_hint), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant,
                    modifier = Modifier.padding(top = KSpacing.md).align(Alignment.CenterHorizontally))
            }
        }
        if (state.doc != null) {
            KComposer(
                value = state.question,
                onValueChange = viewModel::onQuestion,
                placeholder = stringResource(R.string.docs_placeholder),
                isGenerating = false,
                onSend = { viewModel.ask(fallback, onOpenConversation) },
                onStop = {},
                onAttach = onComingSoon,
                onVoice = onComingSoon,
                modifier = Modifier.windowInsetsPadding(WindowInsets.ime.union(WindowInsets.navigationBars))
                    .padding(start = KSpacing.md, end = KSpacing.md, bottom = KSpacing.sm),
            )
        }
    }
}

internal fun formatSize(bytes: Long): String = when {
    bytes >= 1_000_000 -> "%.1f MB".format(bytes / 1_000_000.0)
    bytes >= 1_000 -> "${bytes / 1_000} KB"
    else -> "$bytes B"
}
