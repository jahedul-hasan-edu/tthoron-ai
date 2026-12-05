package ai.tthoron.core.ui

import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KCodeStyle
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp

/** Renders an AI reply (04 §3 markdown mapping, §7.3 code blocks). */
@Composable
fun MarkdownText(text: String, modifier: Modifier = Modifier) {
    val blocks = remember(text) { parseMarkdown(text) }
    val colors = KTheme.colors
    val inlineCodeBg = colors.surfaceVariant
    Column(modifier, verticalArrangement = Arrangement.spacedBy(KSpacing.sm)) {
        blocks.forEach { block ->
            when (block) {
                is MdBlock.Paragraph -> Text(
                    inline(block.text, inlineCodeBg),
                    style = MaterialTheme.typography.bodyLarge,
                    color = colors.onBackground,
                )
                is MdBlock.Heading -> Text(
                    inline(block.text, inlineCodeBg),
                    style = when (block.level) {
                        1 -> MaterialTheme.typography.titleLarge
                        2 -> MaterialTheme.typography.titleMedium
                        else -> MaterialTheme.typography.titleSmall
                    },
                    color = colors.onBackground,
                    modifier = Modifier.padding(top = KSpacing.xs),
                )
                is MdBlock.ListItem -> Row(Modifier.padding(start = KSpacing.xs)) {
                    Text(block.marker, style = MaterialTheme.typography.bodyLarge, color = colors.onBackground, modifier = Modifier.width(22.dp))
                    Text(inline(block.text, inlineCodeBg), style = MaterialTheme.typography.bodyLarge, color = colors.onBackground)
                }
                is MdBlock.Code -> CodeBlock(block.language, block.code)
            }
        }
    }
}

@Composable
fun CodeBlock(language: String, code: String, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    val clipboard = LocalClipboardManager.current
    Column(
        modifier
            .fillMaxWidth()
            .clip(KShapes.small)
            .background(colors.codeBackground),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.surfaceContainerHigh)
                .padding(start = KSpacing.md),
        ) {
            Text(
                language.ifBlank { stringResource(R.string.ui_code) },
                style = MaterialTheme.typography.labelMedium,
                color = colors.onSurfaceVariant,
                modifier = Modifier.weight(1f),
            )
            IconButton(onClick = { clipboard.setText(AnnotatedString(code)) }) {
                Icon(KIcons.Copy, contentDescription = stringResource(R.string.ui_copy_code), tint = colors.onSurfaceVariant, modifier = Modifier.size(18.dp))
            }
        }
        Text(
            code,
            style = KCodeStyle,
            color = colors.onBackground,
            softWrap = false,
            modifier = Modifier
                .horizontalScroll(rememberScrollState())
                .padding(KSpacing.md),
        )
    }
}

private val inlineToken = Regex("""\*\*(.+?)\*\*|`([^`]+)`""")

/** **bold** and `inline code`. */
private fun inline(text: String, codeBackground: Color): AnnotatedString = buildAnnotatedString {
    var last = 0
    for (m in inlineToken.findAll(text)) {
        append(text.substring(last, m.range.first))
        val bold = m.groups[1]
        if (bold != null) {
            withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(bold.value) }
        } else {
            withStyle(SpanStyle(fontFamily = KCodeStyle.fontFamily, background = codeBackground)) { append(m.groupValues[2]) }
        }
        last = m.range.last + 1
    }
    append(text.substring(last))
}
