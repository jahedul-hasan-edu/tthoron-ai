package ai.tthoron.core.data

import ai.tthoron.core.domain.AuthRepository
import ai.tthoron.core.domain.SessionRepository
import ai.tthoron.core.model.AuthError
import ai.tthoron.core.model.OtpChannel
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.delay

/**
 * Simulated sign-in. Google always succeeds; phone needs a valid BD mobile number
 * (01XXXXXXXXX, with or without the leading 0) and the OTP is always 123456.
 */
@Singleton
class FakeAuthRepository @Inject constructor(
    private val session: SessionRepository,
    private val account: FakeAccountRepository,
) : AuthRepository {

    override suspend fun signInWithGoogle(): AuthError? {
        delay(900)
        account.setName("Rahim Uddin")
        session.setSignedIn(true)
        return null
    }

    override suspend fun phoneChannels(): List<OtpChannel> = listOf(OtpChannel.Sms, OtpChannel.WhatsApp)

    override suspend fun requestOtp(phone: String, channel: OtpChannel): AuthError? {
        delay(700)
        return if (isValidBdMobile(phone)) null else AuthError.InvalidPhone
    }

    override suspend fun verifyOtp(phone: String, code: String): AuthError? {
        delay(700)
        if (code != DEMO_OTP) return AuthError.InvalidCode
        account.setName("+880 ${phone.trimStart('0')}")
        session.setSignedIn(true)
        return null
    }

    override suspend fun signOut() = session.setSignedIn(false)

    companion object {
        const val DEMO_OTP = "123456"
        fun isValidBdMobile(phone: String): Boolean = Regex("^0?1[3-9]\\d{8}$").matches(phone)
    }
}
