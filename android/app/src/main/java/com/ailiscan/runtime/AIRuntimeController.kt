package com.ailiscan.runtime

import android.content.Context
import android.util.Log
import com.ailiscan.model.Detection
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject
import java.io.File
import java.util.concurrent.TimeUnit

private const val TAG = "AIRuntimeController"
private const val WS_PORT = 8765
private const val WS_URL = "ws://127.0.0.1:$WS_PORT/ws"
private const val RECONNECT_DELAY_MS = 1_000L

enum class RuntimeState {
    IDLE,
    STARTING,
    LOADING_MODEL,
    READY,
    ERROR,
}

class AIRuntimeController(private val context: Context) {

    private val scope = CoroutineScope(Dispatchers.IO + SupervisorJob())
    private val client = OkHttpClient.Builder()
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .build()

    private val _runtimeState = MutableStateFlow(RuntimeState.IDLE)
    val runtimeState: StateFlow<RuntimeState> = _runtimeState

    private val _detections = MutableStateFlow<List<Detection>>(emptyList())
    val detections: StateFlow<List<Detection>> = _detections

    private var webSocket: WebSocket? = null
    private var wsListener: WebSocketListener? = null

    // JNI-loaded library
    companion object {
        init {
            try {
                System.loadLibrary("airuntime")
                Log.i(TAG, "airuntime native library loaded")
            } catch (e: UnsatisfiedLinkError) {
                Log.w(TAG, "Native library not available (running without inference): ${e.message}")
            }
        }

        @JvmStatic external fun startRuntime(modelPath: String, port: Int): Boolean
        @JvmStatic external fun stopRuntime()
        @JvmStatic external fun pauseRuntime()
        @JvmStatic external fun resumeRuntime()
        @JvmStatic external fun isRuntimeReady(): Boolean
    }

    /** Start the Go runtime and connect the WebSocket client. */
    fun start() {
        if (_runtimeState.value == RuntimeState.READY || _runtimeState.value == RuntimeState.LOADING_MODEL) {
            return
        }
        _runtimeState.value = RuntimeState.STARTING
        scope.launch {
            val modelPath = copyModelToCache()
            val started = try {
                startRuntime(modelPath, WS_PORT)
            } catch (e: UnsatisfiedLinkError) {
                Log.w(TAG, "Native bridge not linked; skipping runtime start")
                false
            }

            if (!started) {
                Log.e(TAG, "Failed to start native runtime")
                _runtimeState.value = RuntimeState.ERROR
                return@launch
            }

            _runtimeState.value = RuntimeState.LOADING_MODEL

            // Wait until the runtime signals ready (poll via JNI)
            val deadline = System.currentTimeMillis() + 30_000L
            var ready = false
            while (System.currentTimeMillis() < deadline) {
                ready = try { isRuntimeReady() } catch (_: UnsatisfiedLinkError) { false }
                if (ready) break
                delay(200)
            }

            if (!ready) {
                Log.e(TAG, "Runtime did not become ready before timeout")
                _runtimeState.value = RuntimeState.ERROR
                return@launch
            }

            _runtimeState.value = RuntimeState.READY
            connectWebSocket()
        }
    }

    /** Send a raw RGBA frame to the Go runtime via the WebSocket. */
    fun sendFrame(rgbaBytes: ByteArray, width: Int, height: Int) {
        val ws = webSocket ?: return
        // Binary frame: [4B width][4B height][RGBA bytes]
        val header = ByteArray(8)
        header[0] = (width shr 24).toByte()
        header[1] = (width shr 16).toByte()
        header[2] = (width shr 8).toByte()
        header[3] = width.toByte()
        header[4] = (height shr 24).toByte()
        header[5] = (height shr 16).toByte()
        header[6] = (height shr 8).toByte()
        header[7] = height.toByte()
        val payload = header + rgbaBytes
        ws.send(okio.ByteString.of(*payload))
    }

    /** Pause inference (called when app goes to background). */
    fun pause() {
        try { pauseRuntime() } catch (_: UnsatisfiedLinkError) {}
        webSocket?.close(1000, "paused")
        webSocket = null
    }

    /** Resume inference (called when app returns to foreground). */
    fun resume() {
        try { resumeRuntime() } catch (_: UnsatisfiedLinkError) {}
        if (_runtimeState.value == RuntimeState.READY && webSocket == null) {
            connectWebSocket()
        }
    }

    /** Stop the runtime completely (called on app termination). */
    fun stop() {
        webSocket?.close(1000, "stopping")
        webSocket = null
        scope.launch {
            try { stopRuntime() } catch (_: UnsatisfiedLinkError) {}
        }
        scope.cancel()
    }

    private fun connectWebSocket() {
        if (webSocket != null) return

        val listener = object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                Log.i(TAG, "WebSocket connected")
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                parseDetectionResult(text)
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                Log.w(TAG, "WebSocket failure: ${t.message}")
                this@AIRuntimeController.webSocket = null
                if (_runtimeState.value == RuntimeState.READY) {
                    scope.launch {
                        delay(RECONNECT_DELAY_MS)
                        connectWebSocket()
                    }
                }
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                Log.i(TAG, "WebSocket closed: $reason")
                this@AIRuntimeController.webSocket = null
            }
        }

        wsListener = listener
        val request = Request.Builder().url(WS_URL).build()
        webSocket = client.newWebSocket(request, listener)
    }

    private fun parseDetectionResult(json: String) {
        try {
            val obj = JSONObject(json)
            if (obj.optString("type") != "detection") return
            val arr = obj.optJSONArray("objects") ?: return
            val list = mutableListOf<Detection>()
            for (i in 0 until arr.length()) {
                val o = arr.getJSONObject(i)
                list.add(
                    Detection(
                        cls = o.getString("class"),
                        confidence = o.getDouble("confidence").toFloat(),
                        x = o.getInt("x"),
                        y = o.getInt("y"),
                        width = o.getInt("width"),
                        height = o.getInt("height"),
                    )
                )
            }
            _detections.value = list
        } catch (e: Exception) {
            Log.w(TAG, "Failed to parse detection result: ${e.message}")
        }
    }

    /** Copy the bundled ONNX model from assets to the app cache directory. */
    private fun copyModelToCache(): String {
        val modelName = "yolov8n.onnx"
        val dest = File(context.cacheDir, modelName)
        if (!dest.exists()) {
            try {
                context.assets.open(modelName).use { input ->
                    dest.outputStream().use { output ->
                        input.copyTo(output)
                    }
                }
                Log.i(TAG, "Model copied to ${dest.absolutePath}")
            } catch (e: Exception) {
                Log.e(TAG, "Failed to copy model from assets: ${e.message}")
            }
        }
        return dest.absolutePath
    }
}
