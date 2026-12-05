package ai.tthoron.feature.auth

import ai.tthoron.core.domain.AuthRepository
import ai.tthoron.core.model.AuthError
import ai.tthoron.core.navigation.OtpRoute
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.navigation.toRoute
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

internal data class SignInUiState(val googleLoading: Boolean = false, val error: AuthError? = null)

@HiltViewModel
internal class SignInViewModel @Inject constructor(private val auth: AuthRepository) : ViewModel() {
    private val _state = MutableStateFlow(SignInUiState())
    val state: StateFlow<SignInUiState> = _state

    /** Session flips to signed-in on success; the app shell reacts to that. */
    fun google() {
        if (_state.value.googleLoading) return
        viewModelScope.launch {
            _state.value = SignInUiState(googleLoading = true)
            _state.value = SignInUiState(error = auth.signInWithGoogle())
        }
    }
}

internal data class PhoneUiState(val phone: String = "", val loading: Boolean = false, val error: AuthError? = null)

@HiltViewModel
internal class PhoneViewModel @Inject constructor(private val auth: AuthRepository) : ViewModel() {
    private val _state = MutableStateFlow(PhoneUiState())
    val state: StateFlow<PhoneUiState> = _state

    fun onPhoneChange(value: String) = _state.update { PhoneUiState(phone = value.filter(Char::isDigit).take(11)) }

    fun submit(onCodeSent: (String) -> Unit) {
        val phone = _state.value.phone
        if (_state.value.loading || phone.isEmpty()) return
        viewModelScope.launch {
            _state.update { it.copy(loading = true, error = null) }
            val error = auth.requestOtp(phone)
            _state.update { it.copy(loading = false, error = error) }
            if (error == null) onCodeSent(phone.trimStart('0'))
        }
    }
}

internal data class OtpUiState(
    val phone: String,
    val code: String = "",
    val loading: Boolean = false,
    val error: AuthError? = null,
    val resendIn: Int = RESEND_SECONDS,
)

private const val RESEND_SECONDS = 30
private const val MAX_ATTEMPTS = 5

@HiltViewModel
internal class OtpViewModel @Inject constructor(
    savedState: SavedStateHandle,
    private val auth: AuthRepository,
) : ViewModel() {
    private val _state = MutableStateFlow(OtpUiState(phone = savedState.toRoute<OtpRoute>().phone))
    val state: StateFlow<OtpUiState> = _state
    private var timer: Job? = null
    private var attempts = 0

    init {
        startTimer()
    }

    fun onCodeChange(value: String) {
        val code = value.filter(Char::isDigit).take(6)
        _state.update { it.copy(code = code, error = if (it.error == AuthError.RateLimited) it.error else null) }
        if (code.length == 6) verify()
    }

    fun verify() {
        val s = _state.value
        if (s.loading || s.code.length != 6 || s.error == AuthError.RateLimited) return
        viewModelScope.launch {
            _state.update { it.copy(loading = true, error = null) }
            val error = auth.verifyOtp(s.phone, s.code)
            attempts++
            val shown = if (error != null && attempts >= MAX_ATTEMPTS) AuthError.RateLimited else error
            _state.update { it.copy(loading = false, error = shown, code = if (error != null) "" else it.code) }
        }
    }

    fun resend() {
        if (_state.value.resendIn > 0) return
        viewModelScope.launch {
            attempts = 0
            _state.update { it.copy(error = null, code = "") }
            _state.update { it.copy(error = auth.requestOtp(it.phone)) }
            startTimer()
        }
    }

    private fun startTimer() {
        timer?.cancel()
        timer = viewModelScope.launch {
            for (s in RESEND_SECONDS downTo 0) {
                _state.update { it.copy(resendIn = s) }
                if (s > 0) delay(1_000)
            }
        }
    }
}
