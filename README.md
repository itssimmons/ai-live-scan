# AI Live Scan

A minimal, production-oriented Android demo that runs **local AI object detection entirely on the device** — no cloud required.

| Component | Technology |
|-----------|------------|
| Android App | Kotlin · Jetpack Compose · CameraX |
| AI Runtime | Go · ONNX Runtime · YOLOv8n |
| Bridge | JNI (Go → Kotlin) |
| IPC | Local WebSocket (`ws://127.0.0.1:8765/ws`) |

---

## Architecture

```text
Android App
│
├── Jetpack Compose UI
├── CameraX (30 FPS, RGBA output)
│
└── AIRuntimeController
        │
        │ JNI  (System.loadLibrary("airuntime"))
        ▼
    Go Runtime  (libairuntime.so)
        │
        ├── WebSocket Server  127.0.0.1:8765
        ├── Inference Engine  (frame-drop queue, depth=1)
        ├── ONNX Runtime
        └── YOLOv8n detector
```

The WebSocket server listens **only** on the loopback interface and is never exposed to the local network.

---

## Quick Start

### 1. Prerequisites

| Tool | Version | Notes |
|------|---------|-------|
| Go | ≥ 1.22 | https://go.dev/dl/ |
| Android NDK | r26+ | Install via Android Studio SDK Manager |
| Android Studio | Hedgehog+ | For building/running the app |
| Python + pip | 3.x | For model export only |
| `ultralytics` pip package | latest | `pip install ultralytics` |

Set `ANDROID_NDK_HOME` or `NDK_PATH` to your NDK directory:

```bash
export ANDROID_NDK_HOME=$HOME/Android/Sdk/ndk/26.3.11579264
```

### 2. Export the YOLO model

```bash
pip install ultralytics
python - <<'EOF'
from ultralytics import YOLO
model = YOLO("yolov8n.pt")
model.export(format="onnx", imgsz=640, opset=12, simplify=True, dynamic=False)
EOF
# Produces yolov8n.onnx in the current directory
cp yolov8n.onnx android/app/src/main/assets/
```

### 3. Build the Go runtime

```bash
chmod +x scripts/build-android.sh
./scripts/build-android.sh
```

This produces:

```
android/app/src/main/jniLibs/
├── arm64-v8a/libairuntime.so
└── x86_64/libairuntime.so
```

### 4. Build and run the Android app

```bash
cd android
./gradlew installDebug
adb shell am start -n com.ailiscan/.MainActivity
```

Or open the `android/` folder in Android Studio and click **Run ▶**.

### 5. Grant camera permission

The app requests the `CAMERA` permission on first launch.

---

## WebSocket Protocol

All messages between Kotlin and Go use this compact protocol.

### Frame submission (binary)

```
Byte 0–3  : image width  (big-endian int32)
Byte 4–7  : image height (big-endian int32)
Byte 8–N  : raw RGBA pixels (width × height × 4 bytes)
```

### Detection result (JSON text)

```json
{
  "type": "detection",
  "objects": [
    { "class": "person", "confidence": 0.94, "x": 120, "y": 80, "width": 220, "height": 480 }
  ],
  "inference_ms": 31,
  "total_detected": 1
}
```

The protocol is designed to be extended with additional capability types (`"type": "ocr"`, `"type": "classify"`, etc.).

---

## Logcat output

Every detection is logged by the Go runtime via the Android logging API:

```
I/AIRuntime: [YOLO] person confidence=0.94 bbox=(120,80,220,480)
I/AIRuntime: [YOLO] bottle confidence=0.87 bbox=(430,210,80,190)
I/AIRuntime: [YOLO] 2 objects detected inference=31ms
```

Filter in logcat: `adb logcat -s AIRuntime`.

---

## Application Lifecycle

| App state | Go runtime | WebSocket | Inference | Camera |
|-----------|-----------|-----------|-----------|--------|
| Foreground | RUNNING | ACTIVE | ACTIVE | ACTIVE |
| Background | IDLE | IDLE | STOPPED | STOPPED |
| Terminated | STOPPED | STOPPED | STOPPED | STOPPED |

The ONNX model remains loaded when the app briefly backgrounds to avoid the costly reload on resume.

---

## Project Structure

```
ai-live-scan/
├── android/                          # Android application (Kotlin/Compose)
│   ├── app/src/main/
│   │   ├── java/com/ailiscan/
│   │   │   ├── MainActivity.kt
│   │   │   ├── camera/CameraManager.kt
│   │   │   ├── model/Detection.kt
│   │   │   ├── runtime/AIRuntimeController.kt
│   │   │   └── ui/
│   │   │       ├── MainScreen.kt
│   │   │       └── DetectionOverlay.kt
│   │   ├── assets/                   # Place yolov8n.onnx here
│   │   └── jniLibs/                  # Built .so files land here
│   └── ...
│
├── runtime/                          # Go AI runtime
│   ├── cmd/server/main.go            # Standalone test binary
│   ├── internal/
│   │   ├── inference/engine.go       # Frame queue + preprocessing
│   │   ├── lifecycle/manager.go      # Lifecycle state machine
│   │   ├── server/websocket.go       # WebSocket server
│   │   └── yolo/detector.go          # YOLOv8 postprocessing
│   ├── jni/bridge.go                 # JNI entry points (Android .so)
│   └── go.mod
│
├── models/README.md                  # Model acquisition guide
├── scripts/build-android.sh          # Build script for .so files
└── README.md
```

---

## Performance

- CameraX delivers frames at up to **30 FPS** with `STRATEGY_KEEP_ONLY_LATEST` back-pressure.
- The inference queue has **depth 1**: if inference is busy, the oldest queued frame is dropped and replaced by the newest.
- YOLOv8n on a modern ARM64 device typically achieves **20–50 FPS** inference.
- Frames are transferred as **raw RGBA bytes** in binary WebSocket frames — no Base64, no extra copies.

---

## Known Limitations

- **ONNX Runtime Go bindings**: `onnxruntime_go` bundles a pre-built `libonnxruntime.so`. Verify the version is compatible with your NDK and Android API level.
- **JNI string handling**: The `bridge.go` JNI stubs use simplified string handling for demonstration. A production build should use `GetStringUTFChars` / `ReleaseStringUTFChars`.
- **accompanist permissions**: The app includes `accompanist-permissions`, but you may prefer the platform permissions APIs or your own permission handling abstraction for production.
- **No GPU delegate**: ONNX Runtime CPU provider is used. Adding the NNAPI or GPU delegate can significantly improve throughput.
- **Model not included**: `yolov8n.onnx` must be obtained separately (see `models/README.md`).
