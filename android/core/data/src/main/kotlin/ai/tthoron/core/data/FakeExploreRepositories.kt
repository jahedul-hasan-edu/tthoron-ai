package ai.tthoron.core.data

import ai.tthoron.core.domain.AgentRepository
import ai.tthoron.core.domain.ImageRepository
import ai.tthoron.core.domain.LibraryRepository
import ai.tthoron.core.domain.WorkspaceRepository
import ai.tthoron.core.model.Agent
import ai.tthoron.core.model.AspectRatio
import ai.tthoron.core.model.GeneratedImage
import ai.tthoron.core.model.ImageStyle
import ai.tthoron.core.model.LibraryFile
import ai.tthoron.core.model.Workspace
import java.util.UUID
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.random.Random
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

private val day = TimeUnit.DAYS.toMillis(1)

@Singleton
class FakeImageRepository @Inject constructor(private val account: FakeAccountRepository) : ImageRepository {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val now = System.currentTimeMillis()
    private val state = MutableStateFlow(
        listOf(
            GeneratedImage("i1", "Rickshaw in the rain, Old Dhaka at dusk", ImageStyle.Photo, AspectRatio.Portrait, 11, now - day, true),
            GeneratedImage("i2", "Logo for a tea stall called Cha Ghor", ImageStyle.Illustration, AspectRatio.Square, 23, now - day, true),
            GeneratedImage("i3", "Paper boat on a river, 3D render", ImageStyle.ThreeD, AspectRatio.Wide, 37, now - 2 * day, true),
            GeneratedImage("i4", "Pencil sketch of a banyan tree", ImageStyle.Sketch, AspectRatio.Square, 41, now - 3 * day, true),
        ),
    )
    override val images: StateFlow<List<GeneratedImage>> = state
    override val creditsPerImage = 8

    override suspend fun generate(prompt: String, style: ImageStyle, aspect: AspectRatio, count: Int) {
        val batch = List(count) {
            GeneratedImage(UUID.randomUUID().toString(), prompt, style, aspect, Random.nextLong(), System.currentTimeMillis(), ready = false)
        }
        account.spend(creditsPerImage * count, "Image generation")
        state.update { batch + it }
        batch.forEachIndexed { i, img ->
            scope.launch {
                delay(2_500L + i * 900L)
                state.update { list -> list.map { if (it.id == img.id) it.copy(ready = true) else it } }
            }
        }
    }
}

@Singleton
class FakeLibraryRepository @Inject constructor() : LibraryRepository {
    private val now = System.currentTimeMillis()
    private val state = MutableStateFlow(
        listOf(
            LibraryFile("f1", "Thesis draft v3.pdf", 2_400_000, now - day),
            LibraryFile("f2", "Shop expenses March.xlsx", 86_000, now - 4 * day),
            LibraryFile("f3", "Cover letter.docx", 41_000, now - 8 * day),
        ),
    )
    override val files: Flow<List<LibraryFile>> = state

    override suspend fun addFile(name: String, sizeBytes: Long) =
        state.update { listOf(LibraryFile(UUID.randomUUID().toString(), name, sizeBytes, System.currentTimeMillis())) + it }
}

@Singleton
class FakeAgentRepository @Inject constructor() : AgentRepository {
    override val agents: Flow<List<Agent>> = flowOf(
        listOf(
            Agent("a1", "Tutor", "Explains any school or university topic step by step", "Learning", 48_200, "Teach me a topic step by step. Start by asking what I want to learn."),
            Agent("a2", "Bangla Writer", "Writes and polishes Bangla essays, posts and letters", "Writing", 31_900, "Help me write in Bangla. Ask what I'm writing first."),
            Agent("a3", "Code Helper", "Reviews, explains and fixes your code", "Coding", 27_400, "Help me with some code. Ask me to paste it."),
            Agent("a4", "Job Coach", "CVs, cover letters and interview practice", "Career", 19_800, "Help me prepare for a job. Ask what role I'm applying for."),
            Agent("a5", "Shop Assistant", "Product descriptions and Facebook posts for small sellers", "Business", 15_100, "Help me write posts for my online shop. Ask what I sell."),
            Agent("a6", "Recipe Guide", "Deshi recipes from what's in your kitchen", "Lifestyle", 12_600, "Suggest a recipe. Ask what ingredients I have."),
        ),
    )
}

@Singleton
class FakeWorkspaceRepository @Inject constructor() : WorkspaceRepository {
    private val all = listOf(
        Workspace("w1", "Thesis", 0xFF6366F1, "I'm writing an MSc thesis on river erosion in Bangladesh. Use formal academic English and cite sources.",
            listOf("Thesis draft v3.pdf", "Field data.csv"), listOf("Literature review outline", "Fix chapter 2 flow", "Methodology wording")),
        Workspace("w2", "Online shop", 0xFFF59E0B, "I sell handmade jewellery on Facebook. Keep replies short, friendly and in Banglish.",
            listOf("Price list.xlsx"), listOf("Eid sale post", "Reply to a late-delivery complaint")),
        Workspace("w3", "Learning Kotlin", 0xFF10B981, "I'm a beginner learning Kotlin for Android. Explain simply with small examples.",
            emptyList(), listOf("What is a coroutine?")),
    )
    override val workspaces: Flow<List<Workspace>> = flowOf(all)
    override fun workspace(id: String): Flow<Workspace?> = workspaces.map { list -> list.firstOrNull { it.id == id } }
}
