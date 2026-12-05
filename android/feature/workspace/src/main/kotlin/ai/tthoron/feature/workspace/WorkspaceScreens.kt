package ai.tthoron.feature.workspace

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KSectionHeader
import ai.tthoron.core.designsystem.component.KSettingsGroup
import ai.tthoron.core.designsystem.component.KSettingsRow
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.WorkspaceRepository
import ai.tthoron.core.model.Workspace
import ai.tthoron.core.navigation.WorkspaceRoute
import ai.tthoron.core.navigation.WorkspacesRoute
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import androidx.navigation.toRoute
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.stateIn

fun NavGraphBuilder.workspaceScreens(onBack: () -> Unit, onOpen: (String) -> Unit, onComingSoon: () -> Unit) {
    composable<WorkspacesRoute> { WorkspacesScreen(onBack, onOpen, onComingSoon) }
    composable<WorkspaceRoute> { WorkspaceDetailScreen(onBack, onComingSoon) }
}

@HiltViewModel
internal class WorkspacesViewModel @Inject constructor(repo: WorkspaceRepository) : ViewModel() {
    val list: StateFlow<List<Workspace>> = repo.workspaces.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), emptyList())
}

@HiltViewModel
internal class WorkspaceDetailViewModel @Inject constructor(savedState: SavedStateHandle, repo: WorkspaceRepository) : ViewModel() {
    val workspace: StateFlow<Workspace?> = repo.workspace(savedState.toRoute<WorkspaceRoute>().id)
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)
}

/** Workspaces (04 §9.13): projects with colour dot and chat count. */
@Composable
internal fun WorkspacesScreen(onBack: () -> Unit, onOpen: (String) -> Unit, onComingSoon: () -> Unit, viewModel: WorkspacesViewModel = hiltViewModel()) {
    val list by viewModel.list.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.workspace_title), onBack)
        Column(Modifier.verticalScroll(rememberScrollState()).navigationBarsPadding().padding(KSpacing.gutter)) {
            KSettingsGroup {
                list.forEachIndexed { i, w ->
                    if (i > 0) HorizontalDivider(color = colors.outline)
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().clickable { onOpen(w.id) }.padding(horizontal = KSpacing.lg, vertical = KSpacing.lg),
                    ) {
                        Box(Modifier.size(12.dp).background(Color(w.colorArgb), CircleShape))
                        Spacer(Modifier.width(KSpacing.lg))
                        Text(w.name, style = MaterialTheme.typography.bodyLarge, color = colors.onBackground, modifier = Modifier.weight(1f))
                        Text(stringResource(R.string.workspace_chats, w.chatTitles.size), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                        Icon(KIcons.ChevronRight, contentDescription = null, tint = colors.onSurfaceVariant)
                    }
                }
            }
            Spacer(Modifier.size(KSpacing.lg))
            KSettingsGroup { KSettingsRow(KIcons.Workspace, stringResource(R.string.workspace_new), onComingSoon) }
        }
    }
}

/** Inside a workspace: instructions card, files and chats. */
@Composable
internal fun WorkspaceDetailScreen(onBack: () -> Unit, onComingSoon: () -> Unit, viewModel: WorkspaceDetailViewModel = hiltViewModel()) {
    val w by viewModel.workspace.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(w?.name.orEmpty(), onBack)
        val ws = w ?: return@Column
        Column(Modifier.verticalScroll(rememberScrollState()).navigationBarsPadding().padding(KSpacing.gutter)) {
            KSectionHeader(stringResource(R.string.workspace_instructions), Modifier.padding(bottom = KSpacing.xs))
            Surface(shape = KShapes.medium, color = colors.surfaceVariant, modifier = Modifier.fillMaxWidth().clickable(onClick = onComingSoon)) {
                Text(ws.instructions, style = MaterialTheme.typography.bodyMedium, color = colors.onBackground, modifier = Modifier.padding(KSpacing.lg))
            }
            KSectionHeader(stringResource(R.string.workspace_files), Modifier.padding(top = KSpacing.xxl, bottom = KSpacing.xs))
            if (ws.files.isEmpty()) {
                Text(stringResource(R.string.workspace_no_files), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant, modifier = Modifier.padding(start = KSpacing.lg))
            } else {
                KSettingsGroup {
                    ws.files.forEachIndexed { i, f ->
                        if (i > 0) HorizontalDivider(color = colors.outline, modifier = Modifier.padding(start = 54.dp))
                        KSettingsRow(KIcons.Docs, f, onComingSoon, showChevron = false)
                    }
                }
            }
            KSectionHeader(stringResource(R.string.workspace_chats_header), Modifier.padding(top = KSpacing.xxl, bottom = KSpacing.xs))
            KSettingsGroup {
                ws.chatTitles.forEachIndexed { i, t ->
                    if (i > 0) HorizontalDivider(color = colors.outline, modifier = Modifier.padding(start = 54.dp))
                    KSettingsRow(KIcons.NewChat, t, onComingSoon)
                }
            }
        }
    }
}
