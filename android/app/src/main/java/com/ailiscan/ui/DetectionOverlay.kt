package com.ailiscan.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.unit.dp
import com.ailiscan.model.Detection

@Composable
fun DetectionOverlay(
    detections: List<Detection>,
    imageWidth: Int,
    imageHeight: Int,
    modifier: Modifier = Modifier,
) {
    Canvas(modifier = modifier.fillMaxSize()) {
        val scaleX = size.width / imageWidth.toFloat()
        val scaleY = size.height / imageHeight.toFloat()

        detections.forEach { det ->
            val left = det.x * scaleX
            val top = det.y * scaleY
            val boxWidth = det.width * scaleX
            val boxHeight = det.height * scaleY

            drawRect(
                color = Color.Green,
                topLeft = Offset(left, top),
                size = Size(boxWidth, boxHeight),
                style = Stroke(width = 2.dp.toPx()),
            )

            drawContext.canvas.nativeCanvas.drawText(
                "${det.cls} ${"%.0f".format(det.confidence * 100)}%",
                left,
                (top - 4).coerceAtLeast(12f),
                android.graphics.Paint().apply {
                    color = android.graphics.Color.GREEN
                    textSize = 32f
                    isFakeBoldText = true
                },
            )
        }
    }
}
