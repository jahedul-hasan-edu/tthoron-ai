package ai.tthoron.app

import ai.tthoron.core.domain.AppSettingsRepository
import ai.tthoron.core.model.ThemeMode
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.stateIn

@HiltViewModel
class MainViewModel @Inject constructor(settings: AppSettingsRepository) : ViewModel() {
    /** null until settings load; the splash screen stays up until then so the theme never flashes. */
    val themeMode: StateFlow<ThemeMode?> = settings.themeMode
        .stateIn(viewModelScope, SharingStarted.Eagerly, null)
}
