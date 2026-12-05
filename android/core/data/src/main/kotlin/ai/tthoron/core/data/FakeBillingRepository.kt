package ai.tthoron.core.data

import ai.tthoron.core.domain.BillingRepository
import ai.tthoron.core.model.PaymentMethod
import ai.tthoron.core.model.Plan
import ai.tthoron.core.model.TopUpPack
import ai.tthoron.core.model.UsageFeature
import ai.tthoron.core.model.UsageReport
import ai.tthoron.core.model.WalletTransaction
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.random.Random
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flowOf

/** Static catalog and a seeded usage history; payments always succeed except Card, which fails once to show the retry path. */
@Singleton
class FakeBillingRepository @Inject constructor(
    private val account: FakeAccountRepository,
) : BillingRepository {

    override val plans: Flow<List<Plan>> = flowOf(
        listOf(
            Plan("free", "Free", 0, 0, listOf("Fast model", "50 credits a day", "Standard image quality", "Chat history")),
            Plan("plus", "Plus", 499, 4_790, listOf("Smart and Fast models", "3,000 credits a month", "HD images", "Docs and Lens", "Priority access"), recommended = true),
            Plan("pro", "Pro", 1_499, 14_390, listOf("All models, including Reasoning", "12,000 credits a month", "HD images, no queue", "Agents and Workspaces", "Early features")),
        ),
    )

    private val packs = listOf(TopUpPack("p500", 500, 99), TopUpPack("p1500", 1_500, 249), TopUpPack("p5000", 5_000, 749))
    override val topUpPacks: Flow<List<TopUpPack>> = flowOf(packs)

    override val transactions: Flow<List<WalletTransaction>> = account.ledger

    override fun usage(days: Int): Flow<UsageReport> {
        val rnd = Random(days)
        val daily = List(days) { i -> if (i == days - 1) 64 else rnd.nextInt(4, 120) }
        val total = daily.sum()
        val chat = total * 58 / 100
        val images = total * 30 / 100
        return flowOf(UsageReport(daily, mapOf(UsageFeature.Chat to chat, UsageFeature.Images to images, UsageFeature.Docs to total - chat - images)))
    }

    private var cardFailedOnce = false

    override suspend fun topUp(packId: String, method: PaymentMethod): Boolean {
        delay(1_500)
        if (method == PaymentMethod.Card && !cardFailedOnce) {
            cardFailedOnce = true
            return false
        }
        val pack = packs.first { it.id == packId }
        val via = when (method) {
            PaymentMethod.Bkash -> "bKash"
            PaymentMethod.Nagad -> "Nagad"
            PaymentMethod.Card -> "Card"
        }
        account.add(pack.credits, "Top up · $via")
        return true
    }

    override suspend fun subscribe(planId: String, yearly: Boolean): Boolean {
        delay(1_200)
        account.setPlan(planId.replaceFirstChar { it.uppercase() })
        return true
    }
}
