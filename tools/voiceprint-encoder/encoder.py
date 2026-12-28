#!/usr/bin/env python3
"""Reference voiceprint encoder for patro.

patro calls `<voiceprint_encoder_path> <wav-path>` with a 16 kHz mono WAV and
expects one JSON object on stdout:

    {"model": "<model-id>", "vector": [0.1, -0.2, ...]}

The model id is the encoder signature stored in the gallery; identification
refuses a gallery whose signature differs from the one the encoder reports.

Requirements: uv (https://docs.astral.sh/uv/) and a sherpa-onnx speaker
embedding model, for example

    curl -LO "https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-recongition-models/wespeaker_en_voxceleb_CAM%2B%2B.onnx"

Point VOICEPRINT_MODEL at the .onnx file and either set voiceprint_encoder_path
to a wrapper script that runs this file, or use `uv run --with sherpa-onnx
python encoder.py` as the wrapper.
"""

import array
import json
import os
import sys
import wave

import sherpa_onnx


def read_wav(path):
    with wave.open(path, "rb") as handle:
        if handle.getsampwidth() != 2:
            raise SystemExit("voiceprint-encoder: expected a 16-bit PCM WAV")
        rate = handle.getframerate()
        channels = handle.getnchannels()
        frames = handle.readframes(handle.getnframes())
    samples = array.array("h")
    samples.frombytes(frames)
    if channels > 1:
        samples = samples[::channels]
    return rate, [s / 32768.0 for s in samples]


def main():
    if len(sys.argv) < 2:
        raise SystemExit("voiceprint-encoder: usage: encoder.py <wav-path>")

    model_path = os.environ.get("VOICEPRINT_MODEL", "").strip()
    if not model_path:
        raise SystemExit("voiceprint-encoder: VOICEPRINT_MODEL is not set")
    if not os.path.exists(model_path):
        raise SystemExit("voiceprint-encoder: VOICEPRINT_MODEL does not exist: " + model_path)

    model_id = os.environ.get("VOICEPRINT_MODEL_ID", "").strip()
    if not model_id:
        model_id = os.path.splitext(os.path.basename(model_path))[0]

    config = sherpa_onnx.SpeakerEmbeddingExtractorConfig(
        model=model_path, num_threads=1, debug=False, provider="cpu"
    )
    extractor = sherpa_onnx.SpeakerEmbeddingExtractor(config)
    rate, waveform = read_wav(sys.argv[1])
    stream = extractor.create_stream()
    stream.accept_waveform(rate, waveform)
    stream.input_finished()
    if not extractor.is_ready(stream):
        raise SystemExit("voiceprint-encoder: audio is too short for an embedding")

    vector = [float(v) for v in extractor.compute(stream)]
    print(json.dumps({"model": model_id, "vector": vector}))


if __name__ == "__main__":
    main()
