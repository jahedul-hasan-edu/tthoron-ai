package ai.tthoron.feature.settings

import ai.tthoron.core.domain.AccountRepository
import ai.tthoron.core.domain.AppSettingsRepository
import ai.tthoron.core.domain.AuthRepository
import ai.tthoron.core.model.Account
import ai.tthoron.core.model.ThemeMode
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

data class SettingsUiState(val account: Account? = null, val themeMode: ThemeMode = ThemeMode.System)

@HiltViewModel
class SettingsViewModel @Inject constructor(
    accounts: AccountRepository,
    private val settings: AppSettingsRepository,
    private val auth: AuthRepository,
) : ViewModel() {

    val uiState: StateFlow<SettingsUiState> = combine(accounts.account, settings.themeMode, ::SettingsUiState)
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), SettingsUiState())

    fun setThemeMode(mode: ThemeMode) {
        viewModelScope.launch { settings.setThemeMode(mode) }
    }

    /** The shell watches the session and returns to Sign in. */
    fun signOut() {
        viewModelScope.launch { auth.signOut() }
    }
}
