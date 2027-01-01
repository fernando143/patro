# patro

[![ci](https://github.com/fernando143/patro/actions/workflows/ci.yml/badge.svg)](https://github.com/fernando143/patro/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/fernando143/patro/branch/main/graph/badge.svg)](https://codecov.io/gh/fernando143/patro)

`patro` is a small, local service written in Go that turns your meeting recordings into a growing Markdown knowledge library.

It watches a folder for new videos (for example, where OBS Studio saves your recordings), sends the audio to [AssemblyAI](https://www.assemblyai.com/) for transcription, and then asks a local AI — [Kimi Code CLI](https://www.kimi.com/code), [Claude Code CLI](https://claude.ai/download), Codex CLI, or the Pi coding agent — to write structured notes. The results are saved locally and organized by topic.

You can also analyze transcripts with AssemblyAI's own LeMUR model by setting `analyzer_backend: lemur` in `config.yaml`.

## What you get

```
knowledge/
├── topics/<slug>.md                  # distilled knowledge per topic, appended over time
├── meetings/<YYYY-MM-DD>-<slug>.md   # full note per meeting (summary, decisions, action items, chapters)
├── transcripts/<transcript_id>.txt   # raw transcript with speaker labels
└── index.md                          # regenerated on every run
```

## What you need before installing

- **Linux, macOS or Windows**
- An **[AssemblyAI](https://www.assemblyai.com/) API key** — transcription runs through their service
- Either **Kimi Code CLI** or **Claude Code CLI** installed locally, if you want to use a local AI to write the notes (Codex CLI and the Pi coding agent work too)
- **Homebrew** for the macOS/Linux install, **Scoop** for Windows, or **Go 1.26+** to build from source

## Quick install (recommended)

```bash
brew tap fernando143/patro https://github.com/fernando143/patro.git
brew trust fernando143/patro  # recent Homebrew requires trusting third-party taps
brew install patro
```

Then run the interactive setup wizard:

```bash
patro init
```

The wizard will:

1. Ask for your AssemblyAI API key.
2. Ask where your recordings folder is.
3. Ask where to write the knowledge library.
4. Ask whether you want to use Kimi or Claude as the note writer (and locate the CLI binary).
5. Write the config file.
6. Optionally install and start a user-level background service.

After it finishes, the service is already running. Check the logs:

- **Linux**: `journalctl --user -u patro -f`
- **macOS**: `log stream --predicate 'process == "patro"'` (or watch the log file configured in the plist)
- **Windows**: see `patro.log` next to your config file (see below)

Check the service status:

- **Linux**: `systemctl --user status patro`
- **macOS**: `launchctl list | grep com.patro`
- **Windows**: the `patro` entry under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

## Windows

Every release ships `patro_<version>_windows_amd64.zip` (and `arm64`). Two ways in:

**Scoop** (recommended — installs and keeps it updated):

```powershell
scoop bucket add patro https://github.com/fernando143/patro
scoop install patro
patro init
```

**Manual**: download the `.zip` from the [releases page](https://github.com/fernando143/patro/releases), extract `patro.exe` somewhere on your `PATH`, then run `patro init`.

Windows has no user-level systemd or LaunchAgent, and both Windows substitutes fail without administrator rights (a real service needs the Service Control Protocol and `sc create`; `schtasks /sc onlogon` is refused for unprivileged users). So the wizard registers the watcher in your **per-user autostart list** (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`) and starts it immediately — no elevation, nothing runs outside your session:

- Check it: `reg query HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v patro`
- Stop the autostart: `reg delete HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v patro /f`
- Logs: `%USERPROFILE%\.config\patro\patro.log`

Because there is no supervisor behind a Run entry, a crashed watcher comes back at your next logon, or right away from the settings screen in `patro run tui`.

The API key goes into your user environment (the Windows spelling of `export`), so the watcher sees it. To set it yourself:

```powershell
setx ASSEMBLYAI_API_KEY "<your-key>"
```

A new shell picks the key up; the wizard has already started the watcher.

### Running via `brew services`

The formula ships a service that runs `patro serve` and logs to Homebrew's `var/log/patro.log`:

```bash
brew services start patro
```

Note that the `brew services` environment does not include your API key. The key must come from the environment — for example, use the service installed by `patro init` instead (which stores the key in a systemd `override.conf` on Linux or in the LaunchAgent plist on macOS), or otherwise export `ASSEMBLYAI_API_KEY` in the service environment.

This channel is macOS/Linux only; on Windows use Scoop or the release zip.

## Manual setup

If you prefer not to use the wizard, create the canonical config file at `~/.config/patro/config.yaml` (`%USERPROFILE%\.config\patro\config.yaml` on Windows). `patro` uses this same file for the service and TUI:

1. `--config PATH` flag (explicit override)
2. `~/.config/patro/config.yaml`

An existing repository-local `./config.yaml` is migrated to the canonical path
only when the canonical file does not exist yet. Once the canonical file
exists, `./config.yaml` is not read implicitly.

Everything relative (`inbox`, `library`, `.state/`, `patro.log`) resolves against the directory containing the config file.

Config keys:

- `inbox`: absolute path to the folder where recordings appear
- `library`: path where the knowledge library should be written
- `video_extensions`: list of extensions that trigger processing
- `stability_checks` / `stability_interval_seconds`: how long to wait for OBS to finish writing a file
- `analyzer_backend`: `kimi`, `claude`, `codex`, `pi`, or `lemur`
- `kimi_path` / `claude_path` / `codex_path` / `pi_path`: absolute path to the CLI binary when running as a service

The AssemblyAI API key is read only from the `ASSEMBLYAI_API_KEY` environment variable — never put it in `config.yaml`:

```bash
export ASSEMBLYAI_API_KEY=<your-key>
```

On Windows that is `setx ASSEMBLYAI_API_KEY "<your-key>"` for the persistent user
environment, or `$env:ASSEMBLYAI_API_KEY = "<your-key>"` for the current PowerShell.

## Usage

After installation, drop or save a video into the configured inbox folder. The service will pick it up once the file stops growing and process it automatically. Stop the watcher with `SIGINT`/`SIGTERM` (Ctrl+C).

You can also run commands manually:

```bash
# Process a single file
patro process /absolute/path/to/meeting.mkv

# Watch the inbox forever
patro serve

# Preview merge candidates across every historical topic (never writes files)
patro reconcile --all --dry-run

# Review and selectively apply historical topic merges
patro run tui  # open Migrate

# Run the full pipeline with fake data, no API calls (great for testing)
patro process --mock /absolute/path/to/any-video.mkv
patro serve --mock

# Print the version
patro --version
```

Already-processed files are tracked in `.state/processed.json` (next to the config file) by file name and size, so they are not reprocessed unless the file changes.

### Migrating pre-v0.4.0 topic libraries

`patro reconcile --all --dry-run` reads every `knowledge/topics/*.md`, computes a deterministic merge plan with the configured embedding backend, and prints titles, paths, cosine scores, impact counts, and content hashes. It does not modify the knowledge library, state, or indexes.

Apply historical merges only through **Migrate** in `patro run tui`. Every proposal must be accepted or rejected independently (with an accept-all shortcut), followed by a final confirmation. Only accepted sources are merged and removed. Before writing, Patro verifies the preview hashes and creates a timestamped backup under `.state/backups/historical-topic-migration/`; stale previews are rejected without mutation. Vector and full-text indexes are rebuilt after a successful migration.

## How it works

1. **Watch**: the `serve` command watches the `inbox` folder for new `.mkv`, `.mp4`, `.mov`, or `.webm` files.
2. **Stabilize**: because OBS writes files progressively, the service waits until the file size is unchanged across `stability_checks` probes spaced `stability_interval_seconds` apart.
3. **Transcribe**: the audio is sent to AssemblyAI (speaker labels, auto chapters, language detection). A raw transcript with speaker labels is saved under `knowledge/transcripts/`.
4. **Analyze**: the transcript is passed to the chosen AI backend (Kimi, Claude, or LeMUR), which returns a structured JSON note.
5. **Write**: a meeting note is saved under `knowledge/meetings/`, topic files are updated under `knowledge/topics/`, and `knowledge/index.md` is regenerated.

## Speaker identification

After AssemblyAI diarizes a recording, it only knows "Speaker A", "Speaker B", "Speaker C" per file — it does not tell patro who those people are. Patro can match each diarized speaker cluster against a local voiceprint gallery and label the transcript **before** the analyzer runs, so recognised names reach the analyzer prompt, the meeting note, the topic sections, and the action-item owners. Speakers that do not match keep their diarized label, and any identification failure (missing encoder, missing ffmpeg, decode error, gallery mismatch) degrades to today's behaviour and never blocks a recording.

The dataset is external to patro: one folder per person containing clean single-voice clips, for example `~/voice-dataset/<person>/*.wav`. Supported clip extensions are `.wav`, `.mp3`, `.m4a`, `.flac`, `.ogg`, `.opus`, `.mkv`, `.mp4`, `.mov`, and `.webm`. Patro reads the dataset once to derive each person's voiceprint and never imports, copies, or stores the clips.

Build the gallery from the dataset:

```bash
patro voices build --dataset ~/voice-dataset
patro voices list                       # show enrolled people and clip counts
```

A build reprocesses every clip from scratch — there is no incremental cache — which is expected and fast enough at this scale. The gallery lives next to the config file (`voiceprints.json` by default) and is deliberately kept out of the knowledge library.

The release ships the encoder. `patro-voiceprint-encoder` — a small native binary built against sherpa-onnx — and the `wespeaker.onnx` model are installed by Homebrew and Scoop next to the `patro` binary, so `brew install patro` (or `scoop install patro`) is all you need: no Python, no `uv`, no extra download. Patro runs it as `<binary> <wav-path>` with a 16 kHz mono WAV and expects one JSON object on stdout:

```json
{"model": "wespeaker_en_voxceleb_CAM++", "vector": [0.1, -0.2, ...]}
```

Patro locates both automatically: the encoder next to its own binary, the model next to the encoder, in `../share/patro/` or in `../libexec/` (Homebrew's layout). Set `voiceprint_encoder_path` and `voiceprint_model` only to override that — for example to point at your own encoder. The bundled one's source is `tools/voiceprint-encoder/encoder.c`; a Python reference with the same contract (needs `uv run --with sherpa-onnx` and the model path in `VOICEPRINT_MODEL`) lives in `tools/voiceprint-encoder/encoder.py`.

The `model` string is the gallery signature: the gallery records the encoder model that built it, and identification refuses a gallery built by a different model.

Speaker identification also requires **`ffmpeg` on PATH** (or set `ffmpeg_path`): each recording is decoded once to 16 kHz mono PCM and streamed in small chunks, and every diarized speaker is written to its own temporary WAV for the encoder.

`voice_match_threshold` (default `0.55`) and `voice_match_margin` (default `0.10`) — the cosine acceptance threshold and the required gap over the runner-up — are starting values; calibrate them on real recordings. There is no forced guess: an unmatched speaker stays unknown and keeps its diarized label (Speaker A/B/C).

## Voice dataset builder

When the recordings are not tied to a known person yet, `patro dataset build`
turns the OBS folder into a per-person dataset without naming anybody: every
recording is cut where the voice changes, a region where two voices overlap is
discarded, and the surviving slices are clustered **globally** across all
recordings into `persona-1`, `persona-2`, … (ordered by speaking time). You
rename the folders afterwards.

```bash
patro dataset build --out ~/voice-dataset [--inbox ~/Videos/obs]
```

```
[ 3/25] 2026-11-25 09-57-23.mp4  33 slices, 24 dropped  36.7s  eta 2m10s
Clustering 5082 slices…
  3102/5082 merged  1980 left  39%  6.1s  eta 9.5s
Found 34 personas
  writing 1200/5082 slices  24%  1.8s  eta 5.8s
```

On a terminal that line is rewritten in place behind a 20-cell bar, plus a
`diarizing…` line while the current recording runs; the clustering and the
slice-writing phases report merged/remaining counts with their own ETA; when stdout is not a
terminal it prints one plain line per recording. The elapsed time per recording
drives the `eta` for the rest of the batch.

```
~/voice-dataset/
├── persona-1/
├── persona-2/
├── dudas/          # slices with a low margin to the runner-up cluster
└── manifest.csv    # video, start, end, duration, cluster, score, margin
```

Every run **replaces `--out` wholesale**: the dataset always mirrors the
recordings currently in the inbox, so a persona folder that no longer comes out
of the input disappears. The tree is assembled in a staging directory next to
`--out` and swapped in at the end, so a failure leaves the previous dataset
intact.

Diarization uses the same sherpa-onnx stack that ships with the encoder: the
pyannote segmentation model plus the wespeaker embedding model, both installed
by Homebrew and Scoop next to `patro`. Slices shorter than 1.5 s are dropped,
edges are padded by 100 ms so the neighboring voice does not bleed in, and the
clustering threshold (`voice_dataset_threshold`, default `0.60`) is biased
towards over-separating: two clusters for one person is cheap to merge, one
cluster with two people is expensive to detect.

```
model.persona-1/…  -- your labelling step: rename each persona-N to the real person
```

## Testing without spending API credits

Use `--mock` mode to verify the whole pipeline without calling AssemblyAI or any AI backend:

```bash
patro process --mock /path/to/a/video.mkv
```

This uses deterministic fake transcripts and analysis, and still writes real output files to the knowledge library. It is the recommended way to check that the installation works.

## Troubleshooting

### Service fails with "ASSEMBLYAI_API_KEY is not set"

Re-run `patro init`, or manually add the key to the service environment (`systemctl --user edit patro` on Linux, the `EnvironmentVariables` dict in `~/Library/LaunchAgents/com.patro.plist` on macOS).

### "'kimi' executable not found" or "'claude' executable not found"

Make sure the CLI is installed and that `config.yaml` points to the absolute path of the binary. Systemd services do not read your shell profile, so relative names like `kimi` may not resolve. `patro init` locates the binary for you.

### Videos are not being processed

- Check that the `inbox` path in `config.yaml` is correct and absolute.
- Check the logs.
- Make sure the video extension is in `video_extensions`.

## Development

Requires Go 1.26 or newer.

### Documentation

The project documentation is served from `docs/` with Docsify. Install the
CLI once and start the local server from the repository root:

```bash
npm install --global docsify-cli@5
docsify serve docs
```

```bash
git clone https://github.com/fernando143/patro.git
cd patro

# Source builds require Git LFS to hydrate the embedded Cybertron model.
git lfs pull

go build ./...
go vet ./...
go test ./...

# Build the binary and run the smoke test (no API key needed)
go build -o patro ./cmd/patro
./patro process --mock /path/to/a/video.mkv
```

Build a local release snapshot with [GoReleaser](https://goreleaser.com/):

```bash
goreleaser release --snapshot --clean
```

Git LFS is only required for source/build contributors. Homebrew and direct
release installs download an ordinary Patro binary with the Cybertron model
already embedded, so they do not download a separate model at runtime.

## Security notes

- The AssemblyAI API key is read only from the `ASSEMBLYAI_API_KEY` environment variable, never from `config.yaml` or the repository.
- The Kimi and Claude backends shell out to your local CLI binaries with `-p`. Make sure you trust the paths configured in `config.yaml`.
- Writes stay under the knowledge library and `.state/` directories.
- Everything runs at user level; no `sudo` is required.
