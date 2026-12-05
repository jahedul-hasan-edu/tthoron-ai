package ai.tthoron.core.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class MarkdownTest {
    @Test
    fun `parses headings lists and closed code fences`() {
        val blocks = parseMarkdown("## Title\n\n- one\n2. two\n\n```kotlin\nval x = 1\n```\nafter")
        assertEquals(
            listOf(
                MdBlock.Heading(2, "Title"),
                MdBlock.ListItem("•", "one"),
                MdBlock.ListItem("2.", "two"),
                MdBlock.Code("kotlin", "val x = 1"),
                MdBlock.Paragraph("after"),
            ),
            blocks,
        )
    }

    @Test
    fun `unterminated fence while streaming becomes a code block`() {
        assertEquals(listOf(MdBlock.Paragraph("Hi"), MdBlock.Code("", "partial")), parseMarkdown("Hi\n```\npartial"))
    }
}
