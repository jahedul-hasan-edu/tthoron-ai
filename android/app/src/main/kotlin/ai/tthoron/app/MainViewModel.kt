package ai.tthoron.app

import ai.tthoron.core.domain.AppSettingsRepository
import ai.tthoron.core.domain.AppStatusRepository
import ai.tthoron.core.model.AppStatus
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import ai.tthoron.core.domain.SessionRepository
import ai.tthoron.core.model.ThemeMode
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn

data class SessionState(val onboardingDone: Boolean, val signedIn: Boolean)

@HiltViewModel
class MainViewModel @Inject constructor(
    settings: AppSettingsRepository,
    session: SessionRepository,
    private val appStatus: AppStatusRepository,
) : ViewModel() {
    /** null until settings load; the splash screen stays up until then so the theme never flashes. */
    val themeMode: StateFlow<ThemeMode?> = settings.themeMode
        .stateIn(viewModelScope, SharingStarted.Eagerly, null)

    /** null until restored; decides the first screen (04 §9.1). */
    val session: StateFlow<SessionState?> = combine(session.onboardingDone, session.signedIn, ::SessionState)
        .stateIn(viewModelScope, SharingStarted.Eagerly, null)

    val status: StateFlow<AppStatus> = appStatus.status.stateIn(viewModelScope, SharingStarted.Eagerly, AppStatus.Ok)
    val retrying = MutableStateFlow(false)

    fun retry() {
        if (retrying.value) return
        viewModelScope.launch {
            retrying.value = true
            appStatus.refresh()
            retrying.value = false
        }
    }

    fun debugOverride(status: AppStatus) = appStatus.debugOverride(status)
}
