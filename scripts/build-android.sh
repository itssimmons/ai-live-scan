#!/usr/bin/env bash
# build-android.sh – Build the Go AI runtime for Android and copy .so files.
set -euo pipefail

# ---------------------------------------------------------------------------
# Configuration
# ---------------------------------------------------------------------------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(dirname "$SCRIPT_DIR")"
RUNTIME_DIR="$REPO_ROOT/runtime"
OUTPUT_BASE="$REPO_ROOT/android/app/src/main/jniLibs"

# Android NDK path – override with NDK_PATH environment variable if needed
NDK_PATH="${NDK_PATH:-${ANDROID_NDK_HOME:-}}"
if [[ -z "${NDK_PATH:-}" ]]; then
    echo "ERROR: Set NDK_PATH or ANDROID_NDK_HOME to your Android NDK directory."
    exit 1
fi

# NDK API level (minimum SDK)
NDK_API="${NDK_API:-26}"

# Go version check
if ! command -v go &>/dev/null; then
    echo "ERROR: 'go' not found. Install Go 1.22+ from https://go.dev/dl/"
    exit 1
fi

GO_VER=$(go version | awk '{print $3}' | sed 's/go//')
echo "Using Go $GO_VER"

# ---------------------------------------------------------------------------
# ABI targets
# ---------------------------------------------------------------------------
declare -A ABIS=(
    ["arm64-v8a"]="aarch64-linux-android"
    ["x86_64"]="x86_64-linux-android"
)

# ---------------------------------------------------------------------------
# Toolchain helper
# ---------------------------------------------------------------------------
find_clang() {
    local triple="$1"
    local api="$2"
    local clang_path
    # NDK pre-built toolchains live under toolchains/llvm/prebuilt/*/bin
    clang_path=$(find "$NDK_PATH/toolchains/llvm/prebuilt" -name "${triple}${api}-clang" 2>/dev/null | head -1)
    if [[ -z "$clang_path" ]]; then
        echo "ERROR: Could not find clang for $triple (API $api) in $NDK_PATH" >&2
        exit 1
    fi
    echo "$clang_path"
}

# ---------------------------------------------------------------------------
# Build
# ---------------------------------------------------------------------------
echo "Building Go runtime for Android…"

cd "$RUNTIME_DIR"

go mod download

for ABI in "${!ABIS[@]}"; do
    TRIPLE="${ABIS[$ABI]}"
    CC=$(find_clang "$TRIPLE" "$NDK_API")
    OUT_DIR="$OUTPUT_BASE/$ABI"
    mkdir -p "$OUT_DIR"

    echo ""
    echo "  ABI: $ABI  triple: $TRIPLE"
    echo "  CC:  $CC"
    echo "  OUT: $OUT_DIR/libairuntime.so"

    CGO_ENABLED=1 \
    GOOS=android \
    GOARCH="$(echo "$ABI" | sed 's/arm64-v8a/arm64/' | sed 's/x86_64/amd64/')" \
    CC="$CC" \
    CGO_CFLAGS="-D__ANDROID_API__=$NDK_API" \
    go build \
        -buildmode=c-shared \
        -tags android \
        -o "$OUT_DIR/libairuntime.so" \
        ./jni/

    echo "  ✓ $OUT_DIR/libairuntime.so"
done

echo ""
echo "Build complete. Libraries placed in:"
for ABI in "${!ABIS[@]}"; do
    echo "  $OUTPUT_BASE/$ABI/libairuntime.so"
done

echo ""
echo "Next steps:"
echo "  1. Place the ONNX model in android/app/src/main/assets/yolov8n.onnx"
echo "  2. Open the 'android/' directory in Android Studio."
echo "  3. Build and run the app on a device or emulator."
