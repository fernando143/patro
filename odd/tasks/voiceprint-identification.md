# Voiceprint speaker identification

Recognise the people speaking in a new OBS recording by comparing their
diarized speaker clusters against a gallery of voiceprints built from an
external dataset of per-person audio clips, and label the transcript before the
analyzer sees it.

## Specs

- **S1** — The dataset is external to patro and is only read once to derive a
  per-person voiceprint; patro never imports, copies or stores the clips.
  > "lo que quiero hacer es construir el dataset, en base a grabaciones pasadas, cortar audios que sean limpios y de una sola persona, luego voy escuchando y organizando en diferentes carpetas segun que persona sea. De ahi en mas vos te encargas de construir el voiceprint para que luego patro pueda identificar, con timestamp y todo."
  > "el dataset es algo externo que no forma parte de este proyecto, es decir, solo quiero construir a partir del dataset la voiceprint de cada persona y luego patro utiliza los voiceprint y listo."
- **S2** — Rebuilding the whole gallery on each build is acceptable; no
  incremental invariant is required.
  > "si es asi no me importa reprocesar todo"
- **S3** — patro must recognise the speaker of a new recording and attach the
  matching label to the diarized speaker, using the utterance timestamps.
  > "entonces en patro debe haber un modulo de reconocimiento de voz para poder asignarle la etiqueta correspondiente para los nuevos audios"
  > "para que luego patro pueda identificar, con timestamp y todo"
- **S4** — Identification runs after transcription and before analysis, so the
  name reaches the analyzer prompt, the meeting note, the topic sections and
  the action-item owners.
- **S5** — A speaker that does not clear the acceptance threshold (or the
  margin over the runner-up) stays with its diarized label, and any
  identification failure degrades to today's behaviour instead of blocking the
  recording.
- **S6** — Utterance start and end timestamps (milliseconds) are part of the
  domain model and survive transcription.
- **S7** — `patro voices build --dataset DIR` builds the gallery from one
  directory per person; the gallery records the encoder model signature and
  identification refuses a gallery built by a different encoder.

## Tasks

| ID | Spec | What | Route | Commit |
|----|------|------|-------|--------|
| T1 | S6 | Utterance timestamps and identity in the domain model, filled by the transcriber | inline | 23e1734 |
| T2 | S1, S3 | Audio adapter: one ffmpeg decode per file into 16 kHz mono PCM, sliced by millisecond offsets | inline | 6de2ef9 |
| T3 | S1, S2, S3, S5, S7 | Voiceprint adapter: encoder CLI port, gallery build/load/save, cosine matcher with threshold and margin | inline | 6de2ef9 |
| T4 | S4, S5 | Config keys and the identify stage between transcription and analysis | inline | 201eb92 |
| T5 | S7 | `patro voices build` / `patro voices list` | inline | 201eb92 |
| T6 | S1-S7 | Docs: README, `config.example.yaml`, AGENTS.md, reference encoder | inline | (docs commit) |

Slice boundaries: S1 = 23e1734 (domain), S2 = 6de2ef9 (audio + voiceprint),
S3 = 201eb92 (config + pipeline + CLI), S4 = documentation. The feature grew
past the ~400-line review slice budget inside S2, which is why the boundary is
recorded here instead of splitting a package that only makes sense whole.

## Log

- **L1** (user): "quiero hacer una funcionalidad de que pueda reconocer voces.
  Contexto: grabo a traves de obs pero obviamente las voces no tienen una
  etiqueta, entonces quiero en base a grabaciones pasadas, juntar todos los
  audios de cada persona, para formar una base de audio por persona, con eso
  generar un fingerprint o voiceprint, entonces en patro debe haber un modulo
  de reconocimiento de voz para poder asignarle la etiqueta correspondiente
  para los nuevos audios. Todavia no hagas nada, solo estoy explorando esta
  problematica"
- **L2** (evidence, measured): AssemblyAI returns per-transcript diarization
  (`speaker_labels`) with utterance `start`/`end` in milliseconds, and its
  "Speaker Identification" task infers names from conversation content — it
  offers no speaker enrollment or verification, so voiceprint matching must be
  local.
- **L3** (evidence, measured): `meeting.Utterance` carries only `Speaker` and
  `Text` (`internal/domain/meeting/meeting.go:14-18`); the transcriber drops the
  SDK's utterance timestamps (`internal/adapter/transcriber/transcriber.go:66-76`).
- **L4** (evidence, measured): `videoPath` is in scope until
  `internal/app/pipeline/pipeline.go:225` and nothing in `pipeline` or `watcher`
  deletes or moves recordings, so the audio is available for the whole
  pipeline; `regenerate` works from a transcript with no audio
  (`internal/app/pipeline/regenerate.go:24`) and therefore cannot identify.
- **L5** (user, design accepted): after the proposed flow was described, the
  user answered "si, implementalo" — the flow, its degradation rules and the
  CLI-based encoder contract are the agreed design.
- **L6** (decision): the speaker-embedding encoder is an external CLI named by
  `voiceprint_encoder_path`, mirroring the existing analyzer CLI backends
  (configured binary, argv contract, explicit "not found" help). Reason:
  speaker-embedding models need an ONNX/torch runtime, and GoReleaser builds
  patro with `CGO_ENABLED=0`, so linking a native inference runtime would break
  the static cross-compiled release matrix.
- **L7** (decision): the gallery lives next to the config file
  (`voiceprints.json`), not inside the knowledge library: a voiceprint
  identifies a real person, and `knowledge/` is user content that is indexed,
  linked and potentially shared.
- **L8** (decision): no embedding cache in this iteration. A full rebuild is
  fast enough at this scale and cheap to keep correct; the user explicitly
  accepted reprocessing the whole dataset (S2).
- **L9** (decision): the mapping of a meeting is written as evidence to
  `<stateDir>/voice/<transcriptID>.json` (cluster, person, score, margin,
  intervals) so a decision can be audited against the audio, without putting
  biometric-derived metadata into the knowledge library.
- **L10** (decision): the diarized label is preserved. `Utterance.Identity`
  carries the recognised name next to `Utterance.Speaker`; both the transcript
  file and the analyzer staging file render `Identity: text` when present and
  `Speaker <label>: text` otherwise.

- **L11** (evidence, measured): `go vet ./...` is clean. `go test ./...` on
  this branch has the same failure set as an unmodified `main`: the five
  `internal/adapter/embed` tests fail on "sha256 mismatch for spago_model.bin"
  and drag down the reconcile and reconciler tests in `cmd/patro` and
  `internal/app/pipeline`. Every package this feature touches passes:
  `internal/adapter/audio`, `internal/adapter/voiceprint`,
  `internal/domain/meeting`, `internal/domain/knowledge`,
  `internal/adapter/transcriber`, `internal/adapter/analyzer`,
  `internal/platform/config`.
- **L12** (evidence, measured): the reference encoder
  (`tools/voiceprint-encoder/encoder.py` with sherpa-onnx 2.0.4 and
  `wespeaker_en_voxceleb_CAM++.onnx`) produced a 512-dimension embedding, and
  `patro voices build --dataset` enrolled two people from three clips with the
  model signature `wespeaker_en_voxceleb_CAM++`. `patro voices list` printed
  them back.
- **L13** (evidence, measured, negative): identification against the real
  encoder on synthetic sine tones matched both clusters to the same person —
  tones are not speech, so this proves the wiring (decode, slice, encode,
  match, thresholds) and nothing about accuracy. The default thresholds
  (0.55 / 0.10) are uncalibrated starting values; calibrating them needs the
  user's real dataset.
- **L14** (decision): the reference encoder reads the model path from
  `VOICEPRINT_MODEL` (and an optional `VOICEPRINT_MODEL_ID`) so the patro-side
  contract stays exactly `<binary> <wav-path>` with one JSON object on stdout.

- **L15** (decision, user): chose streaming over the duration cap to bound
  identification memory. `audio.Open` now streams ffmpeg's s16le output and
  `voiceprint.Identify` routes each chunk to a per-cluster WAV whose header is
  patched with Seek on Close, so peak memory no longer grows with recording
  length. `audio.Decode` stays for the short clips of a gallery build.
- **L16** (evidence, measured): `TestIdentifyRoutesAcrossChunkBoundaries` reads
  7-sample chunks over a recording with a gap between speakers and checks the
  encoder receives exactly the covered samples (1500 ms and 1000 ms worth), so
  chunk boundaries and dropped silence are pinned. The per-cluster WAV is named
  by cluster index, which also removes the speaker label from the temp path.

- **L17** (review follow-up, measured): two review findings from
  `review-be0fb760cd99e14b` were real and are fixed: `Stream.stderr` now holds
  the `*bytes.Buffer` pointer (the value copy froze `len` at 0, so ffmpeg's
  diagnostic never reached the error), and `writeClusters` keeps an active
  segment set so overlapping utterances receive the shared samples in both
  clusters instead of silently truncating the later one. `cluster.samples`
  became `cluster.sampleCount`, and partial `.wav` files are removed when
  writing fails.

- **L18** (decision, user): the encoder must arrive with `brew install patro`
  — no Python, no `uv`. The release now ships `patro-voiceprint-encoder` (a C
  binary built against sherpa-onnx) plus `wespeaker.onnx` next to `patro`, and
  patro resolves them automatically (`voiceprint_encoder_path` /
  `voiceprint_model` stay as overrides).
- **L19** (evidence, measured): the C encoder (`tools/voiceprint-encoder/encoder.c`)
  returns the same 512-dimension vector as the Python reference (cosine
  0.99999998), weighs 17 KB, and needs `libsherpa-onnx-c-api.so` (3.5 MB),
  `libonnxruntime.so` (25 MB) and the 29 MB model. Built with
  `tools/voiceprint-encoder/build.sh linux amd64 <sherpa-dir> <out>`, it runs
  from its own directory via `$ORIGIN` rpath, and a bundled layout
  (`patro` + encoder + libs + `wespeaker.onnx` + config without voiceprint
  keys) built the real gallery with no configuration.
- **L20** (decision): the release workflow gains a 5-way matrix that builds the
  encoder for linux amd64/arm64, darwin amd64/arm64 and windows amd64 from
  pinned sherpa-onnx artifacts (v1.12.39), and GoReleaser packs
  `dist/extra/{{ .Os }}_{{ .Arch }}/*` into each archive; the Homebrew formula
  installs the encoder to `bin` and the libraries plus model to `libexec`,
  which the binary finds through `$ORIGIN/../libexec` / `@loader_path/../libexec`.
  windows/arm64 ships without an encoder (sherpa-onnx has no stable arm64
  windows artifact), so identification stays skipped there.
- **L21** (decision): the model is fetched once per release with a pinned
  sha256 (`00eddc01af58afef93d870df1138e41711619b4b7c1c505b48106ee003daa833`)
  rather than committed to the repository.

- **L22** (review, native stop): lineage `review-3bc93a8fd65f9f16` ended in a
  native stop (`escalated`, `unknown_causality`) on the CRITICAL finding
  R1-001; no acknowledgement or correction route exists for that lineage. The
  finding is real and fixed here: `resolveVoiceprintPaths` now resolves the
  bundled encoder whenever `voiceprint_encoder_path` is empty, so setting only
  `voiceprint_model` no longer disables bundled discovery; a bundled encoder
  without its model now reports nothing installed instead of failing on every
  recording. The sherpa-onnx tarballs are pinned by sha256 per matrix entry.
