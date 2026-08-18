# Models

## YOLO Model for AI Live Scan

This project uses **YOLOv8n** (nano) exported to ONNX format.

### Why YOLOv8n?

- Small footprint (~6 MB ONNX)
- Fast inference on mobile CPUs/NPUs
- 80 COCO classes
- Actively maintained by Ultralytics

### How to obtain the model

**Option A – Convert from PyTorch (recommended)**

```bash
pip install ultralytics
python - <<'EOF'
from ultralytics import YOLO
model = YOLO("yolov8n.pt")       # downloads automatically
model.export(format="onnx",
             imgsz=640,
             opset=12,
             simplify=True,
             dynamic=False)
# Produces yolov8n.onnx in the current directory
EOF
```

**Option B – Pre-exported ONNX (community)**

A pre-converted `yolov8n.onnx` (opset 12, 640×640) is available from the
Ultralytics release page:
https://github.com/ultralytics/assets/releases

**Option C – Alternative models**

Any YOLO model exported to ONNX with a standard output tensor
`[1, 84, 8400]` (YOLOv8 format) should work without code changes.

### Where to place the model

After obtaining `yolov8n.onnx`, place it in the Android app assets:

```
android/app/src/main/assets/yolov8n.onnx
```

The Go runtime will load it from there via the path passed from Kotlin.

### Input / output tensor specification

| | Shape | Type | Description |
|-|-------|------|-------------|
| Input | `[1, 3, 640, 640]` | `float32` | RGB image, normalised 0–1 |
| Output | `[1, 84, 8400]` | `float32` | 80 classes + 4 bbox coords |

### ONNX Runtime

The Go runtime uses
[onnxruntime-go](https://github.com/yalue/onnxruntime_go) which bundles
the ONNX Runtime shared library for Android.

No separate ONNX Runtime installation is required on the device.
