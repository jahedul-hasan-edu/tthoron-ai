package ai.tthoron.feature.lens

import ai.tthoron.core.designsystem.component.KBlockerScreen
import ai.tthoron.core.designsystem.icon.KIcons
import ai.tthoron.core.designsystem.theme.KSpacing
import ai.tthoron.core.domain.ChatRepository
import ai.tthoron.core.navigation.LensRoute
import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import android.widget.Toast
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.ImageCapture
import androidx.camera.core.ImageCaptureException
import androidx.camera.view.LifecycleCameraController
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.rounded.FlashOff
import androidx.compose.material.icons.rounded.FlashOn
import androidx.compose.material.icons.rounded.PhotoCamera
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.viewModelScope
import androidx.navigation.NavGraphBuilder
import androidx.navigation.compose.composable
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.File
import javax.inject.Inject
import kotlinx.coroutines.launch

fun NavGraphBuilder.lensScreen(onBack: () -> Unit, onOpenConversation: (String) -> Unit) {
    composable<LensRoute> { LensScreen(onBack, onOpenConversation) }
}

@HiltViewModel
internal class LensViewModel @Inject constructor(private val chat: ChatRepository) : ViewModel() {
    /** Opens a chat about the captured or picked photo. Upload of the image itself waits for the backend client. */
    fun ask(photoName: String, question: String, onCreated: (String) -> Unit) {
        viewModelScope.launch {
            val id = chat.createConversation(question)
            chat.send(id, "Attached: $photoName\n\n$question")
            onCreated(id)
        }
    }
}

/** Lens (04 §9.10): full-bleed viewfinder, 72 dp shutter, gallery left, flash right. */
@Composable
internal fun LensScreen(onBack: () -> Unit, onOpenConversation: (String) -> Unit, viewModel: LensViewModel = hiltViewModel()) {
    val context = LocalContext.current
    var granted by remember { mutableStateOf(context.hasCamera()) }
    var askedOnce by rememberSaveable { mutableStateOf(false) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        granted = it
        askedOnce = true
    }
    LaunchedEffect(Unit) { if (!granted && !askedOnce) permission.launch(Manifest.permission.CAMERA) }

    val question = stringResource(R.string.lens_question)
    val photoName = stringResource(R.string.lens_photo_name)
    val ask = { viewModel.ask(photoName, question, onOpenConversation) }

    if (!granted) {
        Box {
            KBlockerScreen(
                icon = Icons.Rounded.PhotoCamera,
                title = stringResource(R.string.lens_permission_title),
                body = stringResource(R.string.lens_permission_body),
                actionLabel = stringResource(if (askedOnce) R.string.lens_settings_action else R.string.lens_permission_action),
                onAction = {
                    if (askedOnce) {
                        context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null)))
                    } else {
                        permission.launch(Manifest.permission.CAMERA)
                    }
                },
            )
            IconButton(onClick = onBack, modifier = Modifier.statusBarsPadding().padding(KSpacing.sm)) {
                Icon(KIcons.Close, contentDescription = stringResource(R.string.lens_close))
            }
        }
        return
    }

    val lifecycleOwner = LocalLifecycleOwner.current
    val controller = remember {
        LifecycleCameraController(context).apply { setEnabledUseCases(LifecycleCameraController.IMAGE_CAPTURE) }
    }
    var flash by rememberSaveable { mutableStateOf(false) }
    var capturing by remember { mutableStateOf(false) }
    val gallery = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri -> if (uri != null) ask() }
    val errorText = stringResource(R.string.lens_error)

    Box(Modifier.fillMaxSize().background(Color.Black)) {
        AndroidView(
            factory = { ctx ->
                PreviewView(ctx).apply {
                    scaleType = PreviewView.ScaleType.FILL_CENTER
                    this.controller = controller
                    controller.bindToLifecycle(lifecycleOwner)
                }
            },
            modifier = Modifier.fillMaxSize(),
        )
        IconButton(onClick = onBack, modifier = Modifier.statusBarsPadding().padding(KSpacing.sm)) {
            Icon(KIcons.Close, contentDescription = stringResource(R.string.lens_close), tint = Color.White)
        }
        Text(
            stringResource(R.string.lens_hint),
            color = Color.White,
            style = MaterialTheme.typography.labelLarge,
            modifier = Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(top = 64.dp)
                .background(Color.Black.copy(alpha = 0.45f), CircleShape).padding(horizontal = KSpacing.md, vertical = KSpacing.xs),
        )
        Row(
            horizontalArrangement = Arrangement.SpaceEvenly,
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.align(Alignment.BottomCenter).fillMaxWidth().navigationBarsPadding().padding(bottom = KSpacing.xxl),
        ) {
            IconButton(onClick = { gallery.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                modifier = Modifier.size(48.dp).background(Color.Black.copy(alpha = 0.45f), CircleShape)) {
                Icon(Icons.Outlined.PhotoLibrary, contentDescription = stringResource(R.string.lens_gallery), tint = Color.White)
            }
            val shutterCd = stringResource(R.string.lens_shutter)
            Box(
                contentAlignment = Alignment.Center,
                modifier = Modifier.size(72.dp).border(4.dp, Color.White, CircleShape).padding(6.dp).background(Color.White, CircleShape)
                    .semantics { contentDescription = shutterCd }
                    .clickable(enabled = !capturing) {
                        capturing = true
                        val file = File(context.cacheDir, "lens-${System.currentTimeMillis()}.jpg")
                        controller.takePicture(
                            ImageCapture.OutputFileOptions.Builder(file).build(),
                            ContextCompat.getMainExecutor(context),
                            object : ImageCapture.OnImageSavedCallback {
                                override fun onImageSaved(output: ImageCapture.OutputFileResults) {
                                    capturing = false
                                    ask()
                                }
                                override fun onError(e: ImageCaptureException) {
                                    capturing = false
                                    Toast.makeText(context, errorText, Toast.LENGTH_SHORT).show()
                                }
                            },
                        )
                    },
            ) {
                if (capturing) CircularProgressIndicator(color = Color.Black, strokeWidth = 2.dp, modifier = Modifier.size(28.dp))
            }
            IconButton(
                onClick = {
                    flash = !flash
                    controller.imageCaptureFlashMode = if (flash) ImageCapture.FLASH_MODE_ON else ImageCapture.FLASH_MODE_OFF
                },
                modifier = Modifier.size(48.dp).background(Color.Black.copy(alpha = 0.45f), CircleShape),
            ) {
                Icon(
                    if (flash) Icons.Rounded.FlashOn else Icons.Rounded.FlashOff,
                    contentDescription = stringResource(if (flash) R.string.lens_flash_on else R.string.lens_flash_off),
                    tint = Color.White,
                )
            }
        }
    }
}

private fun Context.hasCamera() = ContextCompat.checkSelfPermission(this, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
