#!/usr/bin/env bash
set -euo pipefail

goos="$1"
goarch="$2"
sherpa="$3"
out="$4"

here="$(cd "$(dirname "$0")" && pwd)"
src="$here/encoder.c"
exe=""

mkdir -p "$out"

case "$goos" in
  linux)
    cc="${CC:-gcc}"
    links=(-L"$sherpa/lib" -lsherpa-onnx-c-api -lonnxruntime)
    rpath=(-Wl,-rpath,'$ORIGIN' -Wl,-rpath,'$ORIGIN/../libexec')
    libglob=("$sherpa/lib/libsherpa-onnx-c-api.so" "$sherpa/lib/libonnxruntime.so")
    ;;
  darwin)
    cc="${CC:-clang}"
    links=(-L"$sherpa/lib" -lsherpa-onnx-c-api -lonnxruntime)
    rpath=(-Wl,-rpath,@loader_path -Wl,-rpath,@loader_path/../libexec)
    libglob=("$sherpa/lib/libsherpa-onnx-c-api.dylib" "$sherpa/lib/libonnxruntime.dylib" "$sherpa"/lib/libonnxruntime.*.dylib)
    ;;
  windows)
    cc="${CC:-x86_64-w64-mingw32-gcc}"
    links=("$sherpa/lib/sherpa-onnx-c-api.dll" "$sherpa/lib/onnxruntime.dll")
    rpath=()
    libglob=("$sherpa"/lib/*.dll)
    exe=".exe"
    ;;
  *)
    echo "unsupported goos: $goos" >&2
    exit 2
    ;;
esac

"$cc" ${CFLAGS_EXTRA:-} -O2 -o "$out/patro-voiceprint-encoder$exe" "$src" \
  -I"$sherpa/include" "${links[@]}" "${rpath[@]}"

"$cc" ${CFLAGS_EXTRA:-} -O2 -o "$out/patro-diarize$exe" "$here/diarize.c" \
  -I"$sherpa/include" "${links[@]}" "${rpath[@]}"

shopt -s nullglob
for f in "${libglob[@]}"; do
  cp -L "$f" "$out/"
done

ls -la "$out"
