package ai.tthoron.feature.onboarding

import ai.tthoron.core.designsystem.component.KPrimaryButton
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.domain.SessionRepository
import ai.tthoron.core.navigation.OnboardingRoute
import androidx.annotation.StringRes
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.launch

fun NavGraphBuilder.onboardingScreen(onDone: () -> Unit) {
    composable<OnboardingRoute> { OnboardingScreen(onDone) }
}

@HiltViewModel
internal class OnboardingViewModel @Inject constructor(private val session: SessionRepository) : ViewModel() {
    fun finish(then: () -> Unit) {
        viewModelScope.launch {
            session.setOnboardingDone()
            then()
        }
    }
}

private data class Panel(val icon: ImageVector, @StringRes val title: Int, @StringRes val body: Int)

@Composable
private fun panels() = listOf(
    Panel(KIcons.Idea, R.string.onboarding_1_title, R.string.onboarding_1_body),
    Panel(KIcons.Image, R.string.onboarding_2_title, R.string.onboarding_2_body),
    Panel(KIcons.Credits, R.string.onboarding_3_title, R.string.onboarding_3_body),
)

/** Onboarding (04 §9.2): 3 swipeable panels, dots, Skip top-right, Get started on the last. */
@Composable
internal fun OnboardingScreen(onDone: () -> Unit, viewModel: OnboardingViewModel = hiltViewModel()) {
    val colors = KTheme.colors
    val panels = panels()
    val pager = rememberPagerState { panels.size }
    val scope = rememberCoroutineScope()
    val last = pager.currentPage == panels.lastIndex
    val finish = { viewModel.finish(onDone) }

    Column(
        Modifier.fillMaxSize().background(colors.background).statusBarsPadding().navigationBarsPadding(),
    ) {
        Box(Modifier.fillMaxWidth().height(56.dp).padding(horizontal = KSpacing.sm), contentAlignment = Alignment.CenterEnd) {
            if (!last) {
                TextButton(onClick = finish) {
                    Text(stringResource(R.string.onboarding_skip), color = colors.onSurfaceVariant, style = MaterialTheme.typography.labelLarge)
                }
            }
        }
        HorizontalPager(state = pager, modifier = Modifier.weight(1f)) { page ->
            val panel = panels[page]
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
                modifier = Modifier.fillMaxSize().padding(horizontal = KSpacing.xxxl),
            ) {
                // Monoline illustration placeholder: theme-aware outlined icon in a ring until final artwork lands.
                Box(
                    Modifier.size(160.dp).border(1.5.dp, colors.outline, CircleShape).padding(28.dp)
                        .background(colors.surfaceVariant, CircleShape),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(panel.icon, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(56.dp))
                }
                Spacer(Modifier.height(KSpacing.huge))
                Text(
                    stringResource(panel.title),
                    style = MaterialTheme.typography.headlineSmall,
                    color = colors.onBackground,
                    textAlign = TextAlign.Center,
                )
                Spacer(Modifier.height(KSpacing.md))
                Text(
                    stringResource(panel.body),
                    style = MaterialTheme.typography.bodyMedium,
                    color = colors.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.widthIn(max = 320.dp),
                )
            }
        }
        val pageCd = stringResource(R.string.onboarding_page_cd, pager.currentPage + 1, panels.size)
        Row(
            horizontalArrangement = Arrangement.spacedBy(KSpacing.sm),
            modifier = Modifier.align(Alignment.CenterHorizontally).padding(vertical = KSpacing.xxl).semantics { contentDescription = pageCd },
        ) {
            repeat(panels.size) { i ->
                val selected = i == pager.currentPage
                val width by animateDpAsState(if (selected) 20.dp else 8.dp, label = "dot-width")
                val color by animateColorAsState(if (selected) colors.onBackground else colors.outline, label = "dot-color")
                Box(Modifier.height(8.dp).size(width, 8.dp).background(color, CircleShape))
            }
        }
        KPrimaryButton(
            text = stringResource(if (last) R.string.onboarding_get_started else R.string.onboarding_next),
            onClick = { if (last) finish() else scope.launch { pager.animateScrollToPage(pager.currentPage + 1) } },
            modifier = Modifier.fillMaxWidth().padding(horizontal = KSpacing.gutter).padding(bottom = KSpacing.lg),
        )
    }
}
