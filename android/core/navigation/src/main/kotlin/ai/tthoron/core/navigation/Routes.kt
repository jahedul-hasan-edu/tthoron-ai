package ai.tthoron.core.navigation

import kotlinx.serialization.Serializable

/** Chat thread. `conversationId == null` is a new, empty chat. */
@Serializable
data class ThreadRoute(val conversationId: String? = null)

@Serializable
data object AccountRoute

@Serializable
data object AppearanceRoute

@Serializable
data object OnboardingRoute

@Serializable
data object SignInRoute

@Serializable
data object PhoneSignInRoute

/** OTP entry for [phone] (national number, no country code), delivered by [channel] (an OtpChannel name). */
@Serializable
data class OtpRoute(val phone: String, val channel: String = "Sms")

@Serializable
data object PlansRoute

@Serializable
data object WalletRoute

@Serializable
data object UsageRoute

@Serializable
data object ImagesRoute

@Serializable
data object DocsRoute

@Serializable
data object AgentsRoute

@Serializable
data object LibraryRoute

@Serializable
data object WorkspacesRoute

@Serializable
data class WorkspaceRoute(val id: String)

@Serializable
data object LensRoute
