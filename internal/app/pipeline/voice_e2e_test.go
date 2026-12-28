package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fernando143/patro/internal/adapter/state"
	"github.com/fernando143/patro/internal/adapter/voiceprint"
	"github.com/fernando143/patro/internal/domain/meeting"
	"github.com/fernando143/patro/internal/platform/config"
)

const mockEncoderScript = `#!/usr/bin/env python3
import array, json, math, sys, wave

w = wave.open(sys.argv[1], "rb")
rate = w.getframerate()
data = w.readframes(w.getnframes())
w.close()
s = array.array("h")
s.frombytes(data)
cross = 0
prev = s[0]
for v in s[1:]:
    if (prev < 0) != (v < 0):
        cross += 1
    prev = v
freq = cross * rate / (2.0 * len(s))
theta = 2 * math.pi * freq / 2000.0
print(json.dumps({"model": "mock-tone-v1", "vector": [math.cos(theta), math.sin(theta)]}))
`

func runCommand(t *testing.T, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v: %s", name, args, err, out)
	}
}

func TestVoiceprintIdentificationEndToEnd(t *testing.T) {
	if os.Getenv("PATRO_VOICEPRINT_E2E") != "1" {
		t.Skip("set PATRO_VOICEPRINT_E2E=1 to run the end-to-end voiceprint check")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}

	root := t.TempDir()
	encoder := filepath.Join(root, "mock-encoder")
	if err := os.WriteFile(encoder, []byte(mockEncoderScript), 0o755); err != nil {
		t.Fatal(err)
	}

	dataset := filepath.Join(root, "dataset")
	for _, person := range []struct {
		name  string
		freq  string
		clips int
	}{
		{"ana", "220", 2},
		{"bruno", "440", 1},
	} {
		dir := filepath.Join(dataset, person.name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= person.clips; i++ {
			runCommand(t, ffmpeg, "-v", "error", "-y",
				"-f", "lavfi", "-i", "sine=frequency="+person.freq+":duration=3",
				"-ac", "1", "-ar", "16000",
				filepath.Join(dir, fmt.Sprintf("clip%d.wav", i)))
		}
	}

	video := filepath.Join(root, "meeting.mkv")
	runCommand(t, ffmpeg, "-v", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=220:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-f", "lavfi", "-i", "sine=frequency=220:duration=4",
		"-f", "lavfi", "-i", "color=c=black:s=160x120:r=5:d=12",
		"-filter_complex", "[0:a][1:a][2:a]concat=n=3:v=0:a=1[a]",
		"-map", "3:v", "-map", "[a]", "-shortest", "-c:v", "mpeg4", "-c:a", "aac", video)

	cfg := newTestCfg(t)
	cfg.VoiceprintEncoderPath = encoder
	cfg.FFmpegPath = ffmpeg
	cfg.VoiceprintGalleryPath = filepath.Join(cfg.Dir, "voiceprints.json")
	cfg.VoiceMatchThreshold = 0.55
	cfg.VoiceMatchMargin = 0.10

	client := voiceprint.CLIEncoder{BinaryPath: encoder, Timeout: 30 * time.Second}
	gallery, report, err := voiceprint.Build(context.Background(), voiceprint.BuildOptions{
		DatasetDir: dataset,
		Encoder:    client,
		FFmpegPath: ffmpeg,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if report.Clips != 3 || len(gallery.People) != 2 {
		t.Fatalf("gallery = %d people / %d clips, want 2 people / 3 clips", len(gallery.People), report.Clips)
	}
	if err := voiceprint.Save(cfg.VoiceprintGalleryPath, gallery); err != nil {
		t.Fatal(err)
	}

	transcribe := func(context.Context, string, *config.Config) (*meeting.TranscriptResult, error) {
		return &meeting.TranscriptResult{
			ID:       "e2e-voice",
			Language: "es",
			Utterances: []meeting.Utterance{
				{Speaker: "A", Text: "hola", Start: 0, End: 4000},
				{Speaker: "B", Text: "chau", Start: 4000, End: 8000},
				{Speaker: "A", Text: "otra vez", Start: 8000, End: 12000},
			},
		}, nil
	}

	st := state.New(cfg.StateDir())
	notePath, err := ProcessVideo(context.Background(), video, cfg, st, nil, transcribe, MockAnalyze, RealIdentify)
	if err != nil {
		t.Fatalf("ProcessVideo: %v", err)
	}
	if !st.IsProcessed(video) {
		t.Error("state.IsProcessed = false after ProcessVideo")
	}

	transcript, err := os.ReadFile(filepath.Join(cfg.Library, "transcripts", "e2e-voice.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "ana: hola\n\nbruno: chau\n\nana: otra vez\n"; string(transcript) != want {
		t.Errorf("transcript = %q, want %q", transcript, want)
	}

	evidence, err := os.ReadFile(filepath.Join(cfg.StateDir(), "voice", "e2e-voice.json"))
	if err != nil {
		t.Fatalf("evidence: %v", err)
	}
	var id voiceprint.Identification
	if err := json.Unmarshal(evidence, &id); err != nil {
		t.Fatal(err)
	}
	if id.Speakers["A"].Person != "ana" || id.Speakers["B"].Person != "bruno" {
		t.Errorf("speakers = %+v, want A=ana B=bruno", id.Speakers)
	}
	if id.Speakers["A"].Score < 0.9 || id.Speakers["B"].Score < 0.9 {
		t.Errorf("scores = A %.3f B %.3f, want both above 0.9", id.Speakers["A"].Score, id.Speakers["B"].Score)
	}
	if got := id.Speakers["A"].Seconds; got < 7.9 || got > 8.1 {
		t.Errorf("A.Seconds = %v, want 8 (two 4s turns combined)", got)
	}
	if notePath == "" {
		t.Error("notePath = empty")
	}
	note, err := os.ReadFile(notePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(note), "Source video") {
		t.Errorf("note is missing the source video line: %s", note)
	}

	t.Logf("transcript:\n%s", transcript)
	t.Logf("evidence:\n%s", evidence)
	_ = python
}
