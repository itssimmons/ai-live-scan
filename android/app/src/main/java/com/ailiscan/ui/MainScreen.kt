package com.ailiscan.ui

import android.Manifest
import android.view.ViewGroup
import androidx.camera.view.PreviewView
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.ailiscan.camera.CameraManager
import com.ailiscan.runtime.AIRuntimeController
import com.ailiscan.runtime.RuntimeState
import com.google.accompanist.permissions.ExperimentalPermissionsApi
import com.google.accompanist.permissions.isGranted
import com.google.accompanist.permissions.rememberPermissionState

@OptIn(ExperimentalPermissionsApi::class)
@Composable
fun MainScreen(runtimeController: AIRuntimeController) {
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current

    val runtimeState by runtimeController.runtimeState.collectAsStateWithLifecycle()
    val detections by runtimeController.detections.collectAsStateWithLifecycle()

    val cameraPermission = rememberPermissionState(Manifest.permission.CAMERA)

    val cameraManager = remember { CameraManager(context, runtimeController) }
    val previewView = remember {
        PreviewView(context).apply {
            layoutParams = ViewGroup.LayoutParams(
                ViewGroup.LayoutParams.MATCH_PARENT,
                ViewGroup.LayoutParams.MATCH_PARENT,
            )
            implementationMode = PreviewView.ImplementationMode.COMPATIBLE
        }
    }

    LaunchedEffect(cameraPermission.status.isGranted) {
        if (cameraPermission.status.isGranted) {
            cameraManager.bindCamera(lifecycleOwner, previewView)
        }
    }

    DisposableEffect(Unit) {
        onDispose { cameraManager.shutdown() }
    }

    Box(modifier = Modifier.fillMaxSize()) {
        if (cameraPermission.status.isGranted) {
            AndroidView(
                factory = { previewView },
                modifier = Modifier.fillMaxSize(),
            )

            if (runtimeState == RuntimeState.READY && detections.isNotEmpty()) {
                DetectionOverlay(
                    detections = detections,
                    imageWidth = 640,
                    imageHeight = 640,
                    modifier = Modifier.fillMaxSize(),
                )
            }
        } else {
            Column(
                modifier = Modifier.fillMaxSize(),
                verticalArrangement = Arrangement.Center,
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text("Camera permission is required.")
                Spacer(modifier = Modifier.height(12.dp))
                Button(onClick = { cameraPermission.launchPermissionRequest() }) {
                    Text("Grant Permission")
                }
            }
        }

        StatusOverlay(
            runtimeState = runtimeState,
            detectionCount = detections.size,
            modifier = Modifier
                .align(Alignment.TopStart)
                .padding(12.dp),
        )
    }

    LaunchedEffect(Unit) {
        if (!cameraPermission.status.isGranted) {
            cameraPermission.launchPermissionRequest()
        }
    }
}

@Composable
private fun StatusOverlay(
    runtimeState: RuntimeState,
    detectionCount: Int,
    modifier: Modifier = Modifier,
) {
    val statusText = when (runtimeState) {
        RuntimeState.IDLE -> "Idle"
        RuntimeState.STARTING -> "Starting AI runtime…"
        RuntimeState.LOADING_MODEL -> "Loading model…"
        RuntimeState.READY -> if (detectionCount > 0) "Detecting… ($detectionCount objects)" else "AI runtime ready"
        RuntimeState.ERROR -> "Runtime error"
    }

    Text(
        text = statusText,
        modifier = modifier
            .background(Color.Black.copy(alpha = 0.5f), shape = MaterialTheme.shapes.small)
            .padding(horizontal = 8.dp, vertical = 4.dp),
        color = Color.White,
        fontSize = 13.sp,
        fontFamily = FontFamily.Monospace,
    )
}
