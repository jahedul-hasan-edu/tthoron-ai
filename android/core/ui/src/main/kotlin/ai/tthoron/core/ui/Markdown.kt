package ai.tthoron.core.ui

/**
 * Small block-level markdown parser for chat replies. Tolerates an unterminated ``` fence,
 * which is the normal state while a reply is streaming.
 * TODO(APP-104): replace with the incremental renderer described in core/ui/SPEC.md (tables, links, nested lists).
 */
sealed interface MdBlock {
    data class Paragraph(val text: String) : MdBlock
    data class Heading(val level: Int, val text: String) : MdBlock
    data class ListItem(val marker: String, val text: String) : MdBlock
    data class Code(val language: String, val code: String) : MdBlock
}

private val bullet = Regex("""^\s*[-*]\s+(.*)$""")
private val numbered = Regex("""^\s*(\d+)[.)]\s+(.*)$""")
private val heading = Regex("""^(#{1,6})\s+(.*)$""")

fun parseMarkdown(text: String): List<MdBlock> {
    val blocks = mutableListOf<MdBlock>()
    val paragraph = StringBuilder()
    fun flush() {
        if (paragraph.isNotBlank()) blocks += MdBlock.Paragraph(paragraph.toString().trim())
        paragraph.clear()
    }

    val lines = text.lines()
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        if (line.trimStart().startsWith("```")) {
            flush()
            val language = line.trimStart().removePrefix("```").trim()
            val code = StringBuilder()
            i++
            while (i < lines.size && !lines[i].trimStart().startsWith("```")) {
                if (code.isNotEmpty()) code.append('\n')
                code.append(lines[i])
                i++
            }
            blocks += MdBlock.Code(language, code.toString())
            i++ // skip closing fence (or run past end while streaming)
            continue
        }
        val h = heading.find(line)
        val b = bullet.find(line)
        val n = numbered.find(line)
        when {
            line.isBlank() -> flush()
            h != null -> { flush(); blocks += MdBlock.Heading(h.groupValues[1].length, h.groupValues[2]) }
            b != null -> { flush(); blocks += MdBlock.ListItem("•", b.groupValues[1]) }
            n != null -> { flush(); blocks += MdBlock.ListItem("${n.groupValues[1]}.", n.groupValues[2]) }
            else -> {
                if (paragraph.isNotEmpty()) paragraph.append('\n')
                paragraph.append(line)
            }
        }
        i++
    }
    flush()
    return blocks
}
