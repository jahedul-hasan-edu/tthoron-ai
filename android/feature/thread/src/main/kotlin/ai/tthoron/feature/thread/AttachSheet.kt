package ai.tthoron.feature.thread

import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KShapes
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.designsystem.theme.KTheme
import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.PhotoCamera
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** A file or photo picked for the next message. Upload happens when the backend client exists. */
internal data class Attachment(val name: String, val uri: Uri?, val isImage: Boolean)

/**
 * Attach sheet (04 §9.7): Camera · Photos · Files. Uses the system Photo Picker and document picker,
 * so no storage permission is needed. The "recent photos" strip needs media permission and is left out.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AttachSheet(onPicked: (List<Attachment>) -> Unit, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val colors = KTheme.colors
    val photoName = stringResource(R.string.thread_attach_photo_name)

    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicturePreview()) { bitmap ->
        if (bitmap != null) onPicked(listOf(Attachment(photoName, null, isImage = true))) else onDismiss()
    }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(5)) { uris ->
        if (uris.isNotEmpty()) onPicked(uris.map { Attachment(context.displayName(it), it, isImage = true) }) else onDismiss()
    }
    val files = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) onPicked(listOf(Attachment(context.displayName(uri), uri, isImage = false))) else onDismiss()
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.surface,
        shape = KShapes.sheet,
    ) {
        Column(Modifier.padding(horizontal = KSpacing.gutter).padding(bottom = KSpacing.xxl)) {
            Text(stringResource(R.string.thread_attach_title), style = MaterialTheme.typography.titleMedium, color = colors.onBackground)
            Spacer(Modifier.height(KSpacing.lg))
            Row(horizontalArrangement = Arrangement.spacedBy(KSpacing.md)) {
                AttachTile(Icons.Outlined.PhotoCamera, stringResource(R.string.thread_attach_camera), Modifier.weight(1f)) { camera.launch(null) }
                AttachTile(Icons.Outlined.PhotoLibrary, stringResource(R.string.thread_attach_photos), Modifier.weight(1f)) {
                    photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                }
                AttachTile(Icons.Outlined.AttachFile, stringResource(R.string.thread_attach_files), Modifier.weight(1f)) {
                    files.launch(arrayOf("application/pdf", "text/*", "application/msword", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"))
                }
            }
        }
    }
}

@Composable
private fun AttachTile(icon: ImageVector, label: String, modifier: Modifier, onClick: () -> Unit) {
    val colors = KTheme.colors
    Surface(shape = KShapes.medium, color = colors.surfaceVariant, modifier = modifier.clickable(onClick = onClick)) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(vertical = KSpacing.lg)) {
            Icon(icon, contentDescription = null, tint = colors.onBackground, modifier = Modifier.size(28.dp))
            Spacer(Modifier.height(KSpacing.sm))
            Text(label, style = MaterialTheme.typography.labelLarge, color = colors.onBackground)
        }
    }
}

/** Removable chips for picked attachments, shown above the composer. */
@Composable
internal fun AttachmentChips(items: List<Attachment>, onRemove: (Attachment) -> Unit, modifier: Modifier = Modifier) {
    val colors = KTheme.colors
    Row(
        horizontalArrangement = Arrangement.spacedBy(KSpacing.sm),
        modifier = modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = KSpacing.md),
    ) {
        items.forEach { a ->
            Surface(shape = KShapes.pill, color = colors.surfaceVariant) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = KSpacing.md)) {
                    Icon(if (a.isImage) KIcons.Image else KIcons.Docs, contentDescription = null, tint = colors.onSurfaceVariant, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.size(KSpacing.xs))
                    Text(a.name, style = MaterialTheme.typography.labelMedium, color = colors.onBackground, maxLines = 1,
                        overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = 160.dp))
                    IconButton(onClick = { onRemove(a) }, modifier = Modifier.size(32.dp)) {
                        Icon(KIcons.Close, contentDescription = stringResource(R.string.thread_attach_remove, a.name), tint = colors.onSurfaceVariant, modifier = Modifier.size(16.dp))
                    }
                }
            }
        }
    }
}

private fun Context.displayName(uri: Uri): String =
    contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
        if (c.moveToFirst()) c.getString(0) else null
    } ?: uri.lastPathSegment ?: "file"
