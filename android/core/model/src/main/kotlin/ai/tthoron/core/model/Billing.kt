package ai.tthoron.core.model

/** Subscription tier. Prices are BDT; yearly is the full-year price. */
data class Plan(
    val id: String,
    val name: String,
    val monthlyBdt: Int,
    val yearlyBdt: Int,
    val features: List<String>,
    val recommended: Boolean = false,
)

data class TopUpPack(val id: String, val credits: Int, val priceBdt: Int)

enum class PaymentMethod { Bkash, Nagad, Card }

/** Wallet ledger entry. Positive [credits] = added, negative = spent. */
data class WalletTransaction(
    val id: String,
    val title: String,
    val epochMs: Long,
    val credits: Long,
    val refunded: Boolean = false,
)

enum class UsageFeature { Chat, Images, Docs }

data class UsageReport(
    /** Credits per day, oldest first; last entry is today. */
    val daily: List<Int>,
    val byFeature: Map<UsageFeature, Int>,
) {
    val total: Int get() = daily.sum()
}

enum class AuthError { InvalidPhone, InvalidCode, RateLimited, Network, ChannelUnavailable }

/** How a phone sign-in code is delivered. The server says which ones work (GET /v1/auth/otp/channels). */
enum class OtpChannel { Sms, WhatsApp }
