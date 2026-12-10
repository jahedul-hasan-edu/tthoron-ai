package ai.tthoron.feature.auth

import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.component.KBackTopBar
import ai.tthoron.core.designsystem.component.KPrimaryButton
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import ai.tthoron.core.designsystem.brand.TthoronMark
import ai.tthoron.core.designsystem.brand.TthoronWordmark
import ai.tthoron.core.model.AuthError
import ai.tthoron.core.model.OtpChannel
import ai.tthoron.core.navigation.OtpRoute
import ai.tthoron.core.navigation.PhoneSignInRoute
import ai.tthoron.core.navigation.SignInRoute
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.FilterChip
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable

/** Sign-in graph (04 §9.3). Success flips the session; the shell then routes to chat. */
fun NavGraphBuilder.authScreens(onBack: () -> Unit, onPhone: () -> Unit, onCodeSent: (String, OtpChannel) -> Unit, onOpenLink: (String) -> Unit) {
    composable<SignInRoute> { SignInScreen(onPhone, onOpenLink) }
    composable<PhoneSignInRoute> { PhoneScreen(onBack, onCodeSent) }
    composable<OtpRoute> { OtpScreen(onBack) }
}

@Composable
private fun SignInScreen(onPhone: () -> Unit, onOpenLink: (String) -> Unit, viewModel: SignInViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.fillMaxSize().background(colors.background).statusBarsPadding().navigationBarsPadding()
            .padding(horizontal = KSpacing.xxl),
    ) {
        Spacer(Modifier.weight(1f))
        BrandMark()
        Spacer(Modifier.height(KSpacing.xxl))
        Text(stringResource(R.string.auth_welcome), style = MaterialTheme.typography.headlineSmall, color = colors.onBackground)
        Spacer(Modifier.height(KSpacing.sm))
        Text(
            stringResource(R.string.auth_subtitle),
            style = MaterialTheme.typography.bodyMedium,
            color = colors.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
        Spacer(Modifier.weight(1f))
        AuthOutlinedButton(stringResource(R.string.auth_google), onClick = viewModel::google, loading = state.googleLoading) { GoogleGlyph() }
        Spacer(Modifier.height(KSpacing.md))
        if (state.phoneAvailable) {
            AuthOutlinedButton(stringResource(R.string.auth_phone), onClick = onPhone, enabled = !state.googleLoading) {
                Icon(KIcons.Phone, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(20.dp))
            }
        }
        state.error?.let { ErrorText(it, Modifier.padding(top = KSpacing.sm)) }
        Spacer(Modifier.height(KSpacing.xxl))
        Text(stringResource(R.string.auth_terms_prefix), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
        Row(verticalAlignment = Alignment.CenterVertically) {
            LinkText(stringResource(R.string.auth_terms)) { onOpenLink("https://tthoron.ai/terms") }
            Text(stringResource(R.string.auth_and), style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
            LinkText(stringResource(R.string.auth_privacy)) { onOpenLink("https://tthoron.ai/privacy") }
        }
        Spacer(Modifier.height(KSpacing.lg))
    }
}

@Composable
private fun PhoneScreen(onBack: () -> Unit, onCodeSent: (String, OtpChannel) -> Unit, viewModel: PhoneViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    val submit = { viewModel.submit(onCodeSent) }

    Column(Modifier.fillMaxSize().background(colors.background).imePadding().navigationBarsPadding()) {
        KBackTopBar("", onBack)
        Column(Modifier.weight(1f).padding(horizontal = KSpacing.xxl)) {
            Text(stringResource(R.string.auth_phone_title), style = MaterialTheme.typography.headlineSmall, color = colors.onBackground)
            Spacer(Modifier.height(KSpacing.sm))
            Text(
                stringResource(if (state.channel == OtpChannel.WhatsApp) R.string.auth_phone_body_whatsapp else R.string.auth_phone_body),
                style = MaterialTheme.typography.bodyMedium,
                color = colors.onSurfaceVariant,
            )
            if (state.channels.size > 1) {
                Spacer(Modifier.height(KSpacing.lg))
                Row(horizontalArrangement = Arrangement.spacedBy(KSpacing.sm)) {
                    state.channels.forEach { ch ->
                        FilterChip(
                            selected = state.channel == ch,
                            onClick = { viewModel.onChannelChange(ch) },
                            label = { Text(stringResource(ch.label())) },
                        )
                    }
                }
            }
            Spacer(Modifier.height(KSpacing.xxl))
            Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(KSpacing.sm)) {
                // Country picker is fixed to Bangladesh for now (04 §9.3 default).
                Box(
                    Modifier.height(56.dp).background(colors.surfaceVariant, KShapes.medium).padding(horizontal = KSpacing.md),
                    contentAlignment = Alignment.Center,
                ) {
                    Text("🇧🇩 +880", style = MaterialTheme.typography.bodyLarge, color = colors.onBackground)
                }
                OutlinedTextField(
                    value = state.phone,
                    onValueChange = viewModel::onPhoneChange,
                    label = { Text(stringResource(R.string.auth_phone_label)) },
                    placeholder = { Text("1712 345678") },
                    singleLine = true,
                    isError = state.error != null,
                    supportingText = state.error?.let { { Text(stringResource(it.message())) } },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone, imeAction = ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { submit() }),
                    shape = KShapes.medium,
                    colors = fieldColors(),
                    modifier = Modifier.weight(1f).focusRequester(focus),
                )
            }
        }
        KPrimaryButton(
            stringResource(R.string.auth_continue),
            onClick = submit,
            enabled = state.phone.length >= 10,
            loading = state.loading,
            modifier = Modifier.fillMaxWidth().padding(KSpacing.gutter),
        )
    }
}

@Composable
private fun OtpScreen(onBack: () -> Unit, viewModel: OtpViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val colors = KTheme.colors
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    val locked = state.error == AuthError.RateLimited

    Column(Modifier.fillMaxSize().background(colors.background).imePadding().navigationBarsPadding()) {
        KBackTopBar("", onBack)
        Column(Modifier.weight(1f).padding(horizontal = KSpacing.xxl)) {
            Text(stringResource(R.string.auth_otp_title), style = MaterialTheme.typography.headlineSmall, color = colors.onBackground)
            Spacer(Modifier.height(KSpacing.sm))
            Text(stringResource(if (state.channel == OtpChannel.WhatsApp) R.string.auth_otp_body_whatsapp else R.string.auth_otp_body, state.phone), style = MaterialTheme.typography.bodyMedium, color = colors.onSurfaceVariant)
            Spacer(Modifier.height(KSpacing.xxl))
            OutlinedTextField(
                value = state.code,
                onValueChange = viewModel::onCodeChange,
                label = { Text(stringResource(R.string.auth_otp_label)) },
                singleLine = true,
                enabled = !locked,
                isError = state.error != null,
                supportingText = {
                    Text(stringResource(state.error?.message() ?: R.string.auth_otp_demo_hint))
                },
                textStyle = MaterialTheme.typography.headlineSmall.copy(letterSpacing = MaterialTheme.typography.headlineSmall.fontSize * 0.4f),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { viewModel.verify() }),
                shape = KShapes.medium,
                colors = fieldColors(),
                modifier = Modifier.fillMaxWidth().focusRequester(focus),
            )
            TextButton(onClick = viewModel::resend, enabled = state.resendIn == 0) {
                Text(
                    if (state.resendIn > 0) stringResource(R.string.auth_resend_in, state.resendIn) else stringResource(R.string.auth_resend),
                    style = MaterialTheme.typography.labelLarge,
                    color = if (state.resendIn > 0) colors.onSurfaceVariant else colors.primary,
                )
            }
        }
        KPrimaryButton(
            stringResource(R.string.auth_verify),
            onClick = viewModel::verify,
            enabled = state.code.length == 6 && !locked,
            loading = state.loading,
            modifier = Modifier.fillMaxWidth().padding(KSpacing.gutter),
        )
    }
}

/** Spark mark over the wordmark; the wordmark ink follows the theme so it reads on light too. */
@Composable
private fun BrandMark() {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        TthoronMark(size = 88.dp, animate = true)
        Spacer(Modifier.height(KSpacing.lg))
        TthoronWordmark(fontSize = 30.dp, ink = KTheme.colors.onBackground)
    }
}

/** Stand-in for the official Google "G" asset; swap for the brand-guideline SVG before release. */
@Composable
private fun GoogleGlyph() {
    Text("G", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold, color = Color(0xFF4285F4))
}

@Composable
private fun AuthOutlinedButton(
    text: String,
    onClick: () -> Unit,
    loading: Boolean = false,
    enabled: Boolean = true,
    leading: @Composable () -> Unit,
) {
    val colors = KTheme.colors
    OutlinedButton(
        onClick = onClick,
        enabled = enabled && !loading,
        shape = KShapes.pill,
        border = BorderStroke(1.dp, colors.outline),
        modifier = Modifier.fillMaxWidth().height(48.dp),
    ) {
        if (loading) {
            CircularProgressIndicator(strokeWidth = 2.dp, color = colors.onBackground, modifier = Modifier.size(20.dp))
        } else {
            leading()
            Spacer(Modifier.width(KSpacing.md))
            Text(text, style = MaterialTheme.typography.labelLarge, color = colors.onBackground)
        }
    }
}

@Composable
private fun LinkText(text: String, onClick: () -> Unit) {
    TextButton(onClick = onClick, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = KSpacing.xs)) {
        Text(text, style = MaterialTheme.typography.bodySmall, color = KTheme.colors.onBackground, fontWeight = FontWeight.Medium)
    }
}

@Composable
private fun ErrorText(error: AuthError, modifier: Modifier = Modifier) {
    Text(stringResource(error.message()), style = MaterialTheme.typography.bodySmall, color = KTheme.colors.danger, modifier = modifier)
}

@Composable
private fun fieldColors() = KTheme.colors.let {
    OutlinedTextFieldDefaults.colors(
        focusedBorderColor = it.onBackground,
        unfocusedBorderColor = it.outline,
        focusedLabelColor = it.onBackground,
        cursorColor = it.onBackground,
        errorBorderColor = it.danger,
        errorLabelColor = it.danger,
        errorSupportingTextColor = it.danger,
    )
}

private fun AuthError.message(): Int = when (this) {
    AuthError.InvalidPhone -> R.string.auth_error_phone
    AuthError.InvalidCode -> R.string.auth_error_code
    AuthError.RateLimited -> R.string.auth_error_rate
    AuthError.Network -> R.string.auth_error_network
    AuthError.ChannelUnavailable -> R.string.auth_error_channel
}

private fun OtpChannel.label(): Int = when (this) {
    OtpChannel.Sms -> R.string.auth_channel_sms
    OtpChannel.WhatsApp -> R.string.auth_channel_whatsapp
}
