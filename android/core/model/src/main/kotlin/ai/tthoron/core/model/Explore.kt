package ai.tthoron.core.model

enum class ImageStyle { Photo, Illustration, ThreeD, Sketch }

enum class AspectRatio(val width: Int, val height: Int) { Square(1, 1), Portrait(3, 4), Wide(16, 9) }

/** A generated image. [seed] drives the placeholder artwork until real image URLs exist. */
data class GeneratedImage(
    val id: String,
    val prompt: String,
    val style: ImageStyle,
    val aspect: AspectRatio,
    val seed: Long,
    val createdAtEpochMs: Long,
    val ready: Boolean,
)

data class LibraryFile(val id: String, val name: String, val sizeBytes: Long, val createdAtEpochMs: Long)

data class Agent(
    val id: String,
    val name: String,
    val description: String,
    val category: String,
    val uses: Int,
    val starterPrompt: String,
)

data class Workspace(
    val id: String,
    val name: String,
    val colorArgb: Long,
    val instructions: String,
    val files: List<String>,
    val chatTitles: List<String>,
)
