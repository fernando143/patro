# Voice dataset builder

Turn the OBS folder of past recordings into a per-person audio dataset without
anyone knowing who is who: cut every recording where the voice changes, throw
away anything with two voices at once, and cluster what is left globally into
`persona-1`, `persona-2`, … so the user only has to rename folders afterwards.

## Specs

- **S1** — Scan the OBS folder for recordings, take the audio of each meeting
  and cut it into slices where the voice changes.
  > "fijate en mi carpeta de Obs hay videos, quiero que tomes todos esos videos, obtengas el audio de cada reunion, de ahi cortes en slices cuando detectes diferentes voces"
- **S2** — Every slice must hold a single voice; a part where more than one
  voice is speaking at once is discarded.
  > "cada split debe cumplir con: debe sonar una voz unica, si hay mas de una voz hablando esa parte se debe descartar"
- **S3** — Group the voices into `persona 1`, `persona 2`, … using only the
  audio fingerprint (no names, no gallery).
  > "agrupar las voces en persona 1, persona 2, etc guiandote solamente por la huella del audio"
- **S4** — Output is a dataset directory outside the vault: one folder per
  persona, a `dudas/` folder for ambiguous slices, and a `manifest.csv` with
  source video, t0, t1, duration, cluster, score and margin.
- **S5** — Bias towards over-separating: two clusters for one person is
  harmless (the user merges them while labelling); one cluster holding two
  people contaminates the dataset. Short, quiet and ambiguous slices are
  discarded or sent to `dudas/`.
  > "Esto es para acelerar el trabajo pesado y tedioso, luego yo me encargo de identificar quien es quien para armar el dataset"
- **S6** — The user labels the folders afterwards; the tool never invents names
  and never reads the voiceprint gallery.
- **S8** — The clustering and slice-writing phases report progress too
  (merged/left counts with ETA, written slices), and clustering scales to a
  14 h inbox (thousands of slices) in seconds.
  > "ahora dice clustering 5082 slices... en este caso tampoco veo avances, quiero algo descriptivo, y de paso fijate si ha quedado bloqueado o si es on3 tambien"
- **S7** — `patro dataset build` reports per-recording progress while it runs
  (`[3/25] … 33 slices, 24 dropped  36.7s  eta 2m10s`, plus the clustering
  step), rewritten in place on a terminal and one plain line per recording when
  stdout is not a terminal.
  > "no me gusta el feedback de progreso que da patro dataset build (inexistente) ... Quiero que me de el progreso, algo como videos procesados 1/20, 2/20 y asi."

## Tasks

| ID | Spec | What | Route | Commit |
|----|------|------|-------|--------|
| T1 | S1, S2, S3 | C diarizer (`tools/voiceprint-encoder/diarize.c`): pyannote segmentation + wespeaker embedding per segment, JSON out | inline | |
| T2 | S1, S2 | Go adapter `internal/adapter/diarize`: CLI port, model resolution, JSON parse | inline | |
| T3 | S2, S3, S4, S5 | `internal/app/dataset`: global agglomerative clustering, overlap/min-duration/ambiguity filters, WAV slices + `dudas/` + `manifest.csv` | inline | |
| T4 | S1, S4 | `patro dataset build --out DIR [--inbox DIR]` | inline | |
| T5 | S1-S6 | Release: ship the diarizer + segmentation model; docs | inline | |
| T7 | S8 | Clustering with a similarity matrix (n x n), cluster/write progress events with ETA | inline | |
| T6 | S7 | Per-recording progress: `dataset.Progress` events, TTY bar with ETA, plain fallback | inline | |

## Log

- **L1** (user, from the sibling patro session): "fijate en mi carpeta de Obs hay
  videos, quiero que tomes todos esos videos, obtengas el audio de cada
  reunion, de ahi cortes en slices cuando detectes diferentes voces, cada split
  debe cumplir con: debe sonar una voz unica, si hay mas de una voz hablando
  esa parte se debe descartar / agrupar las voces en persona 1, persona 2, etc
  guiandote solamente por la huella del audio ... Esto es para acelerar el
  trabajo pesado y tedioso, luego yo me encargo de identificar quien es quien
  para armar el dataset"
- **L2** (user, this session): "quiero que eso mismo lo implementes".
- **L3** (decision): engine is sherpa-onnx, already bundled for the voiceprint
  encoder: pyannote segmentation 3.0 (7 MB) + the existing wespeaker CAM++
  embedding model. No Hugging Face token, no Python, one C binary next to
  `patro`, consistent with the release work.
- **L4** (decision): overlap is detected from the diarizer output itself — two
  segments labelled with different speakers whose time ranges intersect mark an
  overlapped region, and the intersecting part is discarded before clustering.
- **L5** (decision): per-file speaker labels from sherpa-onnx are thrown away;
  the tool re-embeds every segment and clusters **globally** across all
  recordings, which is the only way `persona-1` means the same person in two
  different videos.
- **L6** (decision): the dataset is written under `--out` (default
  `~/voice-dataset`), never inside the knowledge library and never in the OBS
  inbox.
- **L7** (user): "quiero que sea destructivo en el sentido de que siempre va a
  reemplazar lo que haya en el parametro --out ... si en el input quito una
  persona, entonces no aparece esto en el output". Build assembles the tree in
  a staging directory beside `--out` and swaps it in on success, so a rebuild
  mirrors the input exactly and a failed run keeps the previous dataset.

- **L8** (user): "no me gusta el feedback de progreso que da patro dataset
  build (inexistente), ejemplo: patro dataset build ... vamos a darle un toque
  de amor. Quiero que me de el progreso, algo como videos procesados 1/20, 2/20
  y asi. QUe se te ocurre?". Build now emits `dataset.Progress` events (video
  start/done with slices, dropped, elapsed; cluster start/done); the CLI
  renders a 20-cell bar with `[i/N]`, slices, duration and ETA on a terminal
  and one plain line per recording otherwise.
