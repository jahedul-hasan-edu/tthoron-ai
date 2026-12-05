package ai.tthoron.feature.image

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KComposer
import ai.tthoron.core.designsystem.component.KCostChip
import ai.tthoron.core.designsystem.component.KInlineError
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.domain.ImageRepository
import ai.tthoron.core.model.AspectRatio
import ai.tthoron.core.model.GeneratedImage
import ai.tthoron.core.model.ImageStyle
import ai.tthoron.core.navigation.ImagesRoute
import ai.tthoron.core.ui.GeneratedArt
import ai.tthoron.core.ui.Shimmer
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.staggeredgrid.LazyVerticalStaggeredGrid
import androidx.compose.foundation.lazy.staggeredgrid.StaggeredGridCells
import androidx.compose.foundation.lazy.staggeredgrid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

fun NavGraphBuilder.imagesScreen(onBack: () -> Unit, onTopUp: () -> Unit, onComingSoon: () -> Unit) {
    composable<ImagesRoute> { ImagesScreen(onBack, onTopUp, onComingSoon) }
}

private const val BATCH = 2

internal data class ImagesUiState(
    val prompt: String = "",
    val style: ImageStyle = ImageStyle.Photo,
    val aspect: AspectRatio = AspectRatio.Square,
    val images: List<GeneratedImage> = emptyList(),
    val cost: Int = 0,
    val credits: Long = 0,
) {
    val canAfford: Boolean get() = credits >= cost
}

private data class Form(val prompt: String = "", val style: ImageStyle = ImageStyle.Photo, val aspect: AspectRatio = AspectRatio.Square)

@HiltViewModel
internal class ImagesViewModel @Inject constructor(
    private val repo: ImageRepository,
    accounts: AccountRepository,
) : ViewModel() {
    private val form = MutableStateFlow(Form())
    val state: StateFlow<ImagesUiState> = combine(form, repo.images, accounts.account) { f, images, account ->
        ImagesUiState(f.prompt, f.style, f.aspect, images, repo.creditsPerImage * BATCH, account.credits)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), ImagesUiState())

    fun onPrompt(v: String) = form.update { it.copy(prompt = v) }
    fun onStyle(v: ImageStyle) = form.update { it.copy(style = v) }
    fun onAspect(v: AspectRatio) = form.update { it.copy(aspect = v) }

    fun generate() {
        val s = state.value
        val prompt = s.prompt.trim()
        if (prompt.isEmpty() || !s.canAfford) return
        form.update { it.copy(prompt = "") }
        viewModelScope.launch { repo.generate(prompt, s.style, s.aspect, BATCH) }
    }
}

/** Images (04 §9.9): style chips, aspect selector, cost chip, 2-column masonry results. */
@Composable
internal fun ImagesScreen(onBack: () -> Unit, onTopUp: () -> Unit, onComingSoon: () -> Unit, viewModel: ImagesViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.image_title), onBack)
        Box(Modifier.weight(1f)) {
            if (state.images.isEmpty()) {
                Text(stringResource(R.string.image_empty), color = colors.onSurfaceVariant, modifier = Modifier.align(Alignment.Center))
            }
            LazyVerticalStaggeredGrid(
                columns = StaggeredGridCells.Fixed(2),
                contentPadding = PaddingValues(KSpacing.gutter),
                horizontalArrangement = Arrangement.spacedBy(KSpacing.sm),
                verticalItemSpacing = KSpacing.sm,
                modifier = Modifier.fillMaxSize(),
            ) {
                items(state.images, key = { it.id }) { ImageTile(it) }
            }
        }
        Column(Modifier.windowInsetsPadding(WindowInsets.ime.union(WindowInsets.navigationBars))) {
            Row(
                horizontalArrangement = Arrangement.spacedBy(KSpacing.sm),
                modifier = Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = KSpacing.gutter),
            ) {
                ImageStyle.entries.forEach { style ->
                    FilterChip(
                        selected = state.style == style,
                        onClick = { viewModel.onStyle(style) },
                        label = { Text(stringResource(style.label())) },
                        shape = KShapes.pill,
                        colors = FilterChipDefaults.filterChipColors(
                            selectedContainerColor = colors.onBackground,
                            selectedLabelColor = colors.background,
                            labelColor = colors.onBackground,
                        ),
                    )
                }
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().padding(horizontal = KSpacing.gutter, vertical = KSpacing.xs),
            ) {
                SingleChoiceSegmentedButtonRow(Modifier.weight(1f)) {
                    AspectRatio.entries.forEachIndexed { i, a ->
                        SegmentedButton(
                            selected = state.aspect == a,
                            onClick = { viewModel.onAspect(a) },
                            shape = SegmentedButtonDefaults.itemShape(i, AspectRatio.entries.size),
                            icon = {},
                            colors = SegmentedButtonDefaults.colors(
                                activeContainerColor = colors.surfaceContainerHigh,
                                activeContentColor = colors.onBackground,
                                inactiveContainerColor = colors.background,
                                inactiveContentColor = colors.onSurfaceVariant,
                                activeBorderColor = colors.outline,
                                inactiveBorderColor = colors.outline,
                            ),
                        ) { Text("${a.width}:${a.height}", style = MaterialTheme.typography.labelMedium) }
                    }
                }
                KCostChip(stringResource(R.string.image_cost, state.cost), Modifier.padding(start = KSpacing.sm))
            }
            if (!state.canAfford) {
                KInlineError(stringResource(R.string.image_not_enough), stringResource(R.string.image_top_up), onTopUp,
                    Modifier.padding(horizontal = KSpacing.gutter))
            }
            KComposer(
                value = state.prompt,
                onValueChange = viewModel::onPrompt,
                placeholder = stringResource(R.string.image_placeholder),
                isGenerating = false,
                onSend = viewModel::generate,
                onStop = {},
                onAttach = onComingSoon,
                onVoice = onComingSoon,
                enabled = state.canAfford,
                modifier = Modifier.padding(start = KSpacing.md, end = KSpacing.md, bottom = KSpacing.sm, top = KSpacing.xs),
            )
        }
    }
}

@Composable
private fun ImageTile(image: GeneratedImage) {
    val generating = stringResource(R.string.image_generating)
    val mod = Modifier.fillMaxWidth().aspectRatio(image.aspect.width.toFloat() / image.aspect.height).clip(KShapes.medium)
        .semantics { contentDescription = if (image.ready) image.prompt else generating }
    if (image.ready) {
        GeneratedArt(image.seed, mod)
    } else {
        Box(mod) {
            Shimmer(Modifier.fillMaxSize())
            Text(generating, style = MaterialTheme.typography.labelMedium, color = KTheme.colors.onSurfaceVariant, modifier = Modifier.align(Alignment.Center))
        }
    }
}

private fun ImageStyle.label(): Int = when (this) {
    ImageStyle.Photo -> R.string.image_style_photo
    ImageStyle.Illustration -> R.string.image_style_illustration
    ImageStyle.ThreeD -> R.string.image_style_3d
    ImageStyle.Sketch -> R.string.image_style_sketch
}
