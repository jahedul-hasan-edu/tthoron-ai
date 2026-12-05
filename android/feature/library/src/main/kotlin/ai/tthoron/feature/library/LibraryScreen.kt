package ai.tthoron.feature.library

import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.ImageRepository
import ai.tthoron.core.domain.LibraryRepository
import ai.tthoron.core.model.GeneratedImage
import ai.tthoron.core.model.LibraryFile
import ai.tthoron.core.navigation.LibraryRoute
import ai.tthoron.core.ui.GeneratedArt
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn

fun NavGraphBuilder.libraryScreen(onBack: () -> Unit) {
    composable<LibraryRoute> { LibraryScreen(onBack) }
}

internal sealed interface LibraryItem {
    val id: String
    val createdAt: Long
    data class Image(val image: GeneratedImage) : LibraryItem { override val id = image.id; override val createdAt = image.createdAtEpochMs }
    data class File(val file: LibraryFile) : LibraryItem { override val id = file.id; override val createdAt = file.createdAtEpochMs }
}

@HiltViewModel
internal class LibraryViewModel @Inject constructor(images: ImageRepository, files: LibraryRepository) : ViewModel() {
    val items: StateFlow<List<LibraryItem>> = combine(images.images, files.files) { i, f ->
        (i.filter { it.ready }.map(LibraryItem::Image) + f.map(LibraryItem::File)).sortedByDescending { it.createdAt }
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), emptyList())
}

private enum class Filter(val label: Int) { All(R.string.library_all), Images(R.string.library_images), Files(R.string.library_files) }

/** Library (04 §9.12): All · Images · Files, 3-column grid, tap an image for the viewer. */
@Composable
internal fun LibraryScreen(onBack: () -> Unit, viewModel: LibraryViewModel = hiltViewModel()) {
    val all by viewModel.items.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    var filter by rememberSaveable { mutableStateOf(Filter.All) }
    var viewing by remember { mutableStateOf<GeneratedImage?>(null) }
    val shown = when (filter) {
        Filter.All -> all
        Filter.Images -> all.filterIsInstance<LibraryItem.Image>()
        Filter.Files -> all.filterIsInstance<LibraryItem.File>()
    }

    Column(Modifier.fillMaxSize().background(colors.background)) {
        KBackTopBar(stringResource(R.string.library_title), onBack)
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = KSpacing.gutter, vertical = KSpacing.sm)) {
            Filter.entries.forEachIndexed { i, f ->
                SegmentedButton(
                    selected = filter == f,
                    onClick = { filter = f },
                    shape = SegmentedButtonDefaults.itemShape(i, Filter.entries.size),
                    colors = SegmentedButtonDefaults.colors(
                        activeContainerColor = colors.surfaceContainerHigh, activeContentColor = colors.onBackground,
                        inactiveContainerColor = colors.background, inactiveContentColor = colors.onSurfaceVariant,
                        activeBorderColor = colors.outline, inactiveBorderColor = colors.outline,
                    ),
                ) { Text(stringResource(f.label)) }
            }
        }
        if (shown.isEmpty()) {
            Text(stringResource(R.string.library_empty), color = colors.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.padding(KSpacing.xxxl).align(Alignment.CenterHorizontally))
        }
        LazyVerticalGrid(
            columns = GridCells.Fixed(3),
            contentPadding = PaddingValues(KSpacing.gutter),
            horizontalArrangement = Arrangement.spacedBy(KSpacing.xs),
            verticalArrangement = Arrangement.spacedBy(KSpacing.xs),
        ) {
            items(shown, key = { it.id }) { item ->
                val tile = Modifier.aspectRatio(1f).clip(KShapes.small)
                when (item) {
                    is LibraryItem.Image -> GeneratedArt(item.image.seed, tile.clickable { viewing = item.image })
                    is LibraryItem.File -> Column(
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Center,
                        modifier = tile.background(colors.surfaceVariant).padding(KSpacing.sm),
                    ) {
                        Icon(KIcons.Docs, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(28.dp))
                        Spacer(Modifier.height(KSpacing.xs))
                        Text(item.file.name, style = MaterialTheme.typography.labelSmall, color = colors.onBackground, maxLines = 2,
                            overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center)
                    }
                }
            }
        }
    }

    viewing?.let { image ->
        Dialog(onDismissRequest = { viewing = null }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            Box(Modifier.fillMaxSize().background(Color.Black)) {
                GeneratedArt(image.seed, Modifier.fillMaxWidth().aspectRatio(image.aspect.width.toFloat() / image.aspect.height).align(Alignment.Center))
                IconButton(onClick = { viewing = null }, modifier = Modifier.statusBarsPadding().padding(KSpacing.sm)) {
                    Icon(KIcons.Close, contentDescription = stringResource(R.string.library_close), tint = Color.White)
                }
                Text(image.prompt, color = Color.White, style = MaterialTheme.typography.bodyMedium,
                    modifier = Modifier.align(Alignment.BottomStart).padding(KSpacing.xxl))
            }
        }
    }
}
