package ai.tthoron.feature.agents

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KPrimaryButton
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.AgentRepository
import ai.tthoron.core.domain.ChatRepository
import ai.tthoron.core.model.Agent
import ai.tthoron.core.navigation.AgentsRoute
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import dagger.hilt.android.lifecycle.HiltViewModel
import java.text.NumberFormat
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

fun NavGraphBuilder.agentsScreen(onBack: () -> Unit, onOpenConversation: (String) -> Unit) {
    composable<AgentsRoute> { AgentsScreen(onBack, onOpenConversation) }
}

internal data class AgentsUiState(
    val query: String = "",
    val category: String? = null,
    val categories: List<String> = emptyList(),
    val agents: List<Agent> = emptyList(),
)

@HiltViewModel
internal class AgentsViewModel @Inject constructor(repo: AgentRepository, private val chat: ChatRepository) : ViewModel() {
    private val query = MutableStateFlow("")
    private val category = MutableStateFlow<String?>(null)

    val state: StateFlow<AgentsUiState> = combine(repo.agents, query, category) { all, q, c ->
        AgentsUiState(
            query = q,
            category = c,
            categories = all.map { it.category }.distinct(),
            agents = all.filter { (c == null || it.category == c) && (q.isBlank() || it.name.contains(q, true) || it.description.contains(q, true)) },
        )
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), AgentsUiState())

    fun onQuery(v: String) { query.value = v }
    fun onCategory(v: String?) { category.value = v }

    fun start(agent: Agent, onCreated: (String) -> Unit) {
        viewModelScope.launch {
            val id = chat.createConversation(agent.name)
            chat.send(id, agent.starterPrompt)
            onCreated(id)
        }
    }
}

/** Agents (04 §9.11): search, category chips, cards, detail sheet with Start chat. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AgentsScreen(onBack: () -> Unit, onOpenConversation: (String) -> Unit, viewModel: AgentsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    var open by remember { mutableStateOf<Agent?>(null) }

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.agents_title), onBack)
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.padding(horizontal = KSpacing.gutter).fillMaxWidth().height(44.dp).background(colors.surfaceVariant, KShapes.pill)
                .padding(horizontal = KSpacing.lg),
        ) {
            Icon(KIcons.Search, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(20.dp))
            Spacer(Modifier.width(KSpacing.sm))
            Box(Modifier.weight(1f)) {
                if (state.query.isEmpty()) Text(stringResource(R.string.agents_search), color = colors.onSurfaceVariant, style = MaterialTheme.typography.bodyLarge)
                BasicTextField(
                    value = state.query,
                    onValueChange = viewModel::onQuery,
                    singleLine = true,
                    textStyle = MaterialTheme.typography.bodyLarge.copy(color = colors.onBackground),
                    cursorBrush = SolidColor(colors.onBackground),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
        Row(
            horizontalArrangement = Arrangement.spacedBy(KSpacing.sm),
            modifier = Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = KSpacing.gutter, vertical = KSpacing.sm),
        ) {
            (listOf<String?>(null) + state.categories).forEach { c ->
                FilterChip(
                    selected = state.category == c,
                    onClick = { viewModel.onCategory(c) },
                    label = { Text(c ?: stringResource(R.string.agents_all)) },
                    shape = KShapes.pill,
                    colors = FilterChipDefaults.filterChipColors(selectedContainerColor = colors.onBackground, selectedLabelColor = colors.background, labelColor = colors.onBackground),
                )
            }
        }
        if (state.agents.isEmpty()) {
            Text(stringResource(R.string.agents_none), color = colors.onSurfaceVariant, modifier = Modifier.padding(KSpacing.xxl).align(Alignment.CenterHorizontally))
        }
        LazyColumn(contentPadding = PaddingValues(bottom = KSpacing.xxl), modifier = Modifier.navigationBarsPadding()) {
            items(state.agents, key = { it.id }) { agent ->
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().clickable { open = agent }.padding(horizontal = KSpacing.gutter, vertical = KSpacing.md),
                ) {
                    AgentAvatar(agent, 40)
                    Spacer(Modifier.width(KSpacing.md))
                    Column(Modifier.weight(1f)) {
                        Text(agent.name, style = MaterialTheme.typography.titleSmall, color = colors.onBackground)
                        Text(agent.description, style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant, maxLines = 1)
                    }
                    Text(compact(agent.uses), style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant)
                }
            }
        }
    }

    open?.let { agent ->
        ModalBottomSheet(onDismissRequest = { open = null }, containerColor = colors.surface, shape = KShapes.sheet,
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(horizontal = KSpacing.xxl).padding(bottom = KSpacing.xxl)) {
                AgentAvatar(agent, 64)
                Spacer(Modifier.height(KSpacing.md))
                Text(agent.name, style = MaterialTheme.typography.titleLarge, color = colors.onBackground)
                Text("${agent.category} · ${stringResource(R.string.agents_uses, NumberFormat.getIntegerInstance().format(agent.uses))}",
                    style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                Spacer(Modifier.height(KSpacing.lg))
                Text(agent.description, style = MaterialTheme.typography.bodyMedium, color = colors.onBackground)
                Spacer(Modifier.height(KSpacing.xxl))
                KPrimaryButton(stringResource(R.string.agents_start), onClick = {
                    open = null
                    viewModel.start(agent, onOpenConversation)
                }, modifier = Modifier.fillMaxWidth())
            }
        }
    }
}

@Composable
private fun AgentAvatar(agent: Agent, sizeDp: Int) {
    val hue = ((agent.id.hashCode() and 0x7fffffff) * 137) % 360
    Box(Modifier.size(sizeDp.dp).background(Color.hsv(hue.toFloat(), 0.45f, 0.75f), CircleShape), contentAlignment = Alignment.Center) {
        Text(agent.name.take(1), color = Color.White, style = if (sizeDp > 48) MaterialTheme.typography.headlineSmall else MaterialTheme.typography.titleMedium)
    }
}

private fun compact(n: Int): String = if (n >= 1_000) "%.1fk".format(n / 1_000.0) else n.toString()
