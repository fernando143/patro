package voiceprint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/fernando143/patro/internal/adapter/audio"
	"github.com/fernando143/patro/internal/domain/meeting"
)

type fakeEncoder struct {
	model string
	byLen func(samples int) []float32
	calls int
	fail  error
	sizes []int
}

func (f *fakeEncoder) Embed(_ context.Context, wavPath string) (Embedding, error) {
	f.calls++
	if f.fail != nil {
		return Embedding{}, f.fail
	}
	info, err := os.Stat(wavPath)
	if err != nil {
		return Embedding{}, err
	}
	samples := int(info.Size()-44) / 2
	f.sizes = append(f.sizes, samples)
	return Embedding{Model: f.model, Vector: f.byLen(samples)}, nil
}

func TestMain(m *testing.M) {
	if os.Getenv("VP_TEST_ENCODER") != "" {
		if dump := os.Getenv("VP_TEST_ENV_DUMP"); dump != "" {
			os.WriteFile(dump, []byte(strings.Join(os.Environ(), "\n")), 0o644)
		}
		fmt.Print(os.Getenv("VP_TEST_ENCODER"))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCLIEncoderParsesEmbeddingFromStdout(t *testing.T) {
	t.Setenv("VP_TEST_ENCODER", `{"model":"m1","vector":[0.5,-0.25,0.0]}`)
	enc := CLIEncoder{BinaryPath: os.Args[0]}
	got, err := enc.Embed(context.Background(), "clip.wav")
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if got.Model != "m1" {
		t.Errorf("Model = %q, want %q", got.Model, "m1")
	}
	if len(got.Vector) != 3 || got.Vector[1] != -0.25 {
		t.Errorf("Vector = %v, want [0.5 -0.25 0.0]", got.Vector)
	}
}

func TestCLIEncoderRejectsNonJSONOutput(t *testing.T) {
	t.Setenv("VP_TEST_ENCODER", "not json at all")
	enc := CLIEncoder{BinaryPath: os.Args[0]}
	if _, err := enc.Embed(context.Background(), "clip.wav"); err == nil {
		t.Fatal("Embed error = nil, want an error for non-JSON output")
	}
}

func TestCLIEncoderRejectsEmptyVector(t *testing.T) {
	t.Setenv("VP_TEST_ENCODER", `{"model":"m1","vector":[]}`)
	enc := CLIEncoder{BinaryPath: os.Args[0]}
	if _, err := enc.Embed(context.Background(), "clip.wav"); err == nil {
		t.Fatal("Embed error = nil, want an error for an empty vector")
	}
}

func TestCLIEncoderMissingBinary(t *testing.T) {
	enc := CLIEncoder{BinaryPath: filepath.Join(t.TempDir(), "no-such-encoder")}
	if _, err := enc.Embed(context.Background(), "clip.wav"); err == nil {
		t.Fatal("Embed error = nil, want an error when the encoder binary is missing")
	}
}

func requireFFmpeg(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	return path
}

func writeClip(t *testing.T, path string, seconds int) {
	t.Helper()
	samples := make([]int16, audio.SampleRate*seconds)
	for i := range samples {
		samples[i] = int16(i % 3000)
	}
	if err := audio.WriteWAV(path, audio.SampleRate, samples); err != nil {
		t.Fatal(err)
	}
}

func TestBuildAveragesPerPerson(t *testing.T) {
	ffmpeg := requireFFmpeg(t)
	dir := t.TempDir()
	for person, lengths := range map[string][]int{"ana": {1, 3}, "bruno": {2, 4}} {
		if err := os.MkdirAll(filepath.Join(dir, person), 0o755); err != nil {
			t.Fatal(err)
		}
		for i, seconds := range lengths {
			writeClip(t, filepath.Join(dir, person, fmt.Sprintf("clip%d.wav", i)), seconds)
		}
	}

	enc := &fakeEncoder{model: "m1", byLen: func(n int) []float32 {
		return []float32{float32(n) / 1000, 1}
	}}

	gallery, report, err := Build(context.Background(), BuildOptions{
		DatasetDir: dir, Encoder: enc, FFmpegPath: ffmpeg, Now: func() time.Time { return time.Unix(0, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if report.Clips != 4 {
		t.Errorf("report.Clips = %d, want 4", report.Clips)
	}
	if gallery.Model != "m1" || gallery.Dim != 2 {
		t.Errorf("gallery signature = %q/%d, want m1/2", gallery.Model, gallery.Dim)
	}
	if len(gallery.People) != 2 {
		t.Fatalf("People = %v, want ana and bruno", gallery.People)
	}
	ana := gallery.People["ana"]
	if ana.Clips != 2 {
		t.Errorf("ana.Clips = %d, want 2", ana.Clips)
	}
	if got := ana.Vector[0]; got != 32 {
		t.Errorf("ana.Vector[0] = %v, want 32 (mean of 16 and 48)", got)
	}
	bruno := gallery.People["bruno"]
	if got := bruno.Vector[0]; got != 48 {
		t.Errorf("bruno.Vector[0] = %v, want 48 (mean of 32 and 64)", got)
	}
}

func TestBuildRejectsEmptyDataset(t *testing.T) {
	ffmpeg := requireFFmpeg(t)
	enc := &fakeEncoder{model: "m1", byLen: func(int) []float32 { return []float32{1} }}
	if _, _, err := Build(context.Background(), BuildOptions{
		DatasetDir: t.TempDir(), Encoder: enc, FFmpegPath: ffmpeg,
	}); err == nil {
		t.Fatal("Build error = nil, want an error when no person directory holds audio")
	}
}

func TestBuildRejectsMixedModels(t *testing.T) {
	ffmpeg := requireFFmpeg(t)
	dir := t.TempDir()
	for person, model := range map[string]string{"ana": "m1", "bruno": "m2"} {
		if err := os.MkdirAll(filepath.Join(dir, person), 0o755); err != nil {
			t.Fatal(err)
		}
		writeClip(t, filepath.Join(dir, person, "clip.wav"), 1)
		_ = model
	}
	calls := 0
	enc := &mixedModelEncoder{calls: &calls}
	if _, _, err := Build(context.Background(), BuildOptions{
		DatasetDir: dir, Encoder: enc, FFmpegPath: ffmpeg,
	}); err == nil {
		t.Fatal("Build error = nil, want an error when clips report different models")
	}
}

type mixedModelEncoder struct{ calls *int }

func (m *mixedModelEncoder) Embed(_ context.Context, _ string) (Embedding, error) {
	*m.calls++
	model := "m1"
	if *m.calls > 1 {
		model = "m2"
	}
	return Embedding{Model: model, Vector: []float32{1}}, nil
}

func TestBuildPropagatesEncoderError(t *testing.T) {
	ffmpeg := requireFFmpeg(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ana"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeClip(t, filepath.Join(dir, "ana", "clip.wav"), 1)
	enc := &fakeEncoder{model: "m1", fail: errors.New("boom")}
	if _, _, err := Build(context.Background(), BuildOptions{
		DatasetDir: dir, Encoder: enc, FFmpegPath: ffmpeg,
	}); err == nil {
		t.Fatal("Build error = nil, want the encoder error to surface")
	}
}

func TestGallerySaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "voiceprints.json")
	want := &Gallery{
		Version: 1,
		Model:   "m1",
		Dim:     2,
		People:  map[string]Person{"ana": {Vector: []float32{0.1, 0.2}, Clips: 3, Seconds: 12.5}},
	}
	if err := Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600 for biometric data", info.Mode().Perm())
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Model != "m1" || got.Dim != 2 || len(got.People) != 1 || got.People["ana"].Clips != 3 {
		t.Errorf("Load = %+v, want the saved gallery back", got)
	}
}

func TestLoadMissingGallery(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "voiceprints.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load error = %v, want os.ErrNotExist", err)
	}
}

func galleryFor() *Gallery {
	return &Gallery{
		Version: 1,
		Model:   "m1",
		Dim:     2,
		People: map[string]Person{
			"ana":   {Vector: []float32{1, 0}},
			"bruno": {Vector: []float32{0, 1}},
		},
	}
}

func TestMatchAcceptance(t *testing.T) {
	th := Thresholds{Match: 0.60, Margin: 0.10}
	tests := []struct {
		name       string
		vector     []float32
		gallery    *Gallery
		wantPerson string
	}{
		{"clear winner", []float32{1, 0}, galleryFor(), "ana"},
		{"below threshold", []float32{0, 1}, &Gallery{Version: 1, Model: "m1", Dim: 2, People: map[string]Person{"ana": {Vector: []float32{1, 0}}}}, ""},
		{"unknown when gallery is empty", []float32{1, 0}, &Gallery{Version: 1, Model: "m1", Dim: 2, People: map[string]Person{}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			person, _, _, err := Match(tt.vector, tt.gallery, th)
			if err != nil {
				t.Fatalf("Match: %v", err)
			}
			if person != tt.wantPerson {
				t.Errorf("person = %q, want %q", person, tt.wantPerson)
			}
		})
	}
}

func TestMatchRejectsAmbiguousWinner(t *testing.T) {
	g := &Gallery{
		Version: 1,
		Model:   "m1",
		Dim:     2,
		People: map[string]Person{
			"ana":   {Vector: []float32{1, 0}},
			"bruno": {Vector: []float32{1, 0.05}},
		},
	}
	person, score, margin, err := Match([]float32{1, 0.02}, g, Thresholds{Match: 0.60, Margin: 0.10})
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	if person != "" {
		t.Errorf("person = %q (score %.3f margin %.3f), want unknown when the margin is too small", person, score, margin)
	}
}

func TestMatchRejectsDimensionMismatch(t *testing.T) {
	if _, _, _, err := Match([]float32{1, 0, 0}, galleryFor(), Thresholds{Match: 0.6, Margin: 0.1}); err == nil {
		t.Fatal("Match error = nil, want an error when the vector has the wrong dimension")
	}
}

func TestCosineOfIdenticalVectorsIsOne(t *testing.T) {
	if got := cosine([]float32{1, 2, 3}, []float32{1, 2, 3}); math.Abs(got-1) > 1e-6 {
		t.Errorf("cosine = %v, want 1", got)
	}
	if got := cosine([]float32{1, 0}, []float32{0, 1}); math.Abs(got) > 1e-6 {
		t.Errorf("cosine = %v, want 0", got)
	}
	if got := cosine([]float32{0, 0}, []float32{1, 0}); got != 0 {
		t.Errorf("cosine of a zero vector = %v, want 0", got)
	}
}

type sliceReader struct {
	samples []int16
	chunk   int
	pos     int
}

func (r *sliceReader) SampleRate() int { return audio.SampleRate }

func (r *sliceReader) Read(p []int16) (int, error) {
	if r.pos >= len(r.samples) {
		return 0, io.EOF
	}
	n := len(p)
	if r.chunk > 0 && n > r.chunk {
		n = r.chunk
	}
	if rest := len(r.samples) - r.pos; n > rest {
		n = rest
	}
	copy(p, r.samples[r.pos:r.pos+n])
	r.pos += n
	return n, nil
}

func (r *sliceReader) Close() error { return nil }

func streamOf(samples []int16, chunk int) *sliceReader {
	return &sliceReader{samples: samples, chunk: chunk}
}

func pcmOf(seconds int) *audio.PCM {
	samples := make([]int16, audio.SampleRate*seconds)
	for i := range samples {
		samples[i] = int16(i % 1000)
	}
	return &audio.PCM{SampleRate: audio.SampleRate, Samples: samples}
}

func utterances() []meeting.Utterance {
	return []meeting.Utterance{
		{Speaker: "A", Start: 0, End: 2000, Text: "one"},
		{Speaker: "B", Start: 2000, End: 3000, Text: "two"},
		{Speaker: "A", Start: 3000, End: 4000, Text: "three"},
		{Speaker: "C", Start: 4000, End: 4300, Text: "too short"},
	}
}

func TestIdentifyGroupsSpeakerClusters(t *testing.T) {
	enc := &fakeEncoder{model: "m1", byLen: func(n int) []float32 {
		if n >= audio.SampleRate*3 {
			return []float32{1, 0}
		}
		return []float32{0, 1}
	}}
	id, err := Identify(context.Background(), IdentifyOptions{
		Samples:           streamOf(pcmOf(6).Samples, 0),
		Utterances:        utterances(),
		Encoder:           enc,
		Gallery:           galleryFor(),
		Thresholds:        Thresholds{Match: 0.60, Margin: 0.10},
		WorkDir:           t.TempDir(),
		MinClusterSeconds: 1,
	})
	if err != nil {
		t.Fatalf("Identify: %v", err)
	}
	if id.Model != "m1" {
		t.Errorf("Model = %q, want m1", id.Model)
	}
	if enc.calls != 2 {
		t.Errorf("encoder calls = %d, want 2 (cluster A of 3s and cluster B of 1s)", enc.calls)
	}
	a, ok := id.Speakers["A"]
	if !ok {
		t.Fatalf("Speakers = %v, want a result for A", id.Speakers)
	}
	if a.Person != "ana" {
		t.Errorf("A.Person = %q, want ana", a.Person)
	}
	if len(a.Intervals) != 2 || a.Intervals[0][0] != 0 || a.Intervals[1][0] != 3000 {
		t.Errorf("A.Intervals = %v, want [[0 2000] [3000 4000]]", a.Intervals)
	}
	if a.Seconds < 2.9 || a.Seconds > 3.1 {
		t.Errorf("A.Seconds = %v, want ~3", a.Seconds)
	}
	b := id.Speakers["B"]
	if b.Person != "bruno" {
		t.Errorf("B.Person = %q, want bruno", b.Person)
	}
}

func TestIdentifyLeavesShortClustersUnknown(t *testing.T) {
	enc := &fakeEncoder{model: "m1", byLen: func(int) []float32 { return []float32{1, 0} }}
	id, err := Identify(context.Background(), IdentifyOptions{
		Samples:           streamOf(pcmOf(6).Samples, 0),
		Utterances:        utterances(),
		Encoder:           enc,
		Gallery:           galleryFor(),
		Thresholds:        Thresholds{Match: 0.60, Margin: 0.10},
		WorkDir:           t.TempDir(),
		MinClusterSeconds: 1,
	})
	if err != nil {
		t.Fatalf("Identify: %v", err)
	}
	if c := id.Speakers["C"]; c.Person != "" {
		t.Errorf("C.Person = %q, want empty for a 0.3s cluster", c.Person)
	}
}

func TestIdentifyRejectsModelMismatch(t *testing.T) {
	enc := &fakeEncoder{model: "other", byLen: func(int) []float32 { return []float32{1, 0} }}
	_, err := Identify(context.Background(), IdentifyOptions{
		Samples:           streamOf(pcmOf(6).Samples, 0),
		Utterances:        utterances(),
		Encoder:           enc,
		Gallery:           galleryFor(),
		Thresholds:        Thresholds{Match: 0.60, Margin: 0.10},
		WorkDir:           t.TempDir(),
		MinClusterSeconds: 1,
	})
	if err == nil {
		t.Fatal("Identify error = nil, want an error when the encoder model differs from the gallery")
	}
}

func TestIdentificationJSONShape(t *testing.T) {
	id := &Identification{
		Model: "m1",
		Speakers: map[string]SpeakerResult{
			"A": {Person: "ana", Score: 0.9, Margin: 0.4, Seconds: 12, Intervals: [][2]int64{{0, 500}}},
		},
	}
	data, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	var back Identification
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.Speakers["A"].Person != "ana" || back.Speakers["A"].Intervals[0][1] != 500 {
		t.Errorf("round trip = %+v, want the same identification", back)
	}
}

func TestIdentifyRoutesAcrossChunkBoundaries(t *testing.T) {
	pcm := pcmOf(3)
	enc := &fakeEncoder{model: "m1", byLen: func(int) []float32 { return []float32{1, 0} }}
	id, err := Identify(context.Background(), IdentifyOptions{
		Samples: streamOf(pcm.Samples, 7),
		Utterances: []meeting.Utterance{
			{Speaker: "A", Start: 0, End: 1500},
			{Speaker: "B", Start: 2000, End: 3000},
		},
		Encoder:           enc,
		Gallery:           galleryFor(),
		Thresholds:        Thresholds{Match: 0.60, Margin: 0.10},
		WorkDir:           t.TempDir(),
		MinClusterSeconds: 1,
	})
	if err != nil {
		t.Fatalf("Identify: %v", err)
	}
	want := []int{1500 * 16, 1000 * 16}
	if len(enc.sizes) != 2 || enc.sizes[0] != want[0] || enc.sizes[1] != want[1] {
		t.Errorf("encoder saw sample counts %v, want %v (silence between utterances must be dropped)", enc.sizes, want)
	}
	if got := id.Speakers["A"].Seconds; got < 1.49 || got > 1.51 {
		t.Errorf("A.Seconds = %v, want 1.5", got)
	}
	if got := id.Speakers["B"].Seconds; got < 0.99 || got > 1.01 {
		t.Errorf("B.Seconds = %v, want 1.0", got)
	}
}

func TestIdentifyDuplicatesSamplesForOverlappingUtterances(t *testing.T) {
	pcm := pcmOf(3)
	enc := &fakeEncoder{model: "m1", byLen: func(int) []float32 { return []float32{1, 0} }}
	_, err := Identify(context.Background(), IdentifyOptions{
		Samples: streamOf(pcm.Samples, 5),
		Utterances: []meeting.Utterance{
			{Speaker: "A", Start: 0, End: 2000},
			{Speaker: "B", Start: 1000, End: 3000},
		},
		Encoder:           enc,
		Gallery:           galleryFor(),
		Thresholds:        Thresholds{Match: 0.60, Margin: 0.10},
		WorkDir:           t.TempDir(),
		MinClusterSeconds: 1,
	})
	if err != nil {
		t.Fatalf("Identify: %v", err)
	}
	want := []int{2000 * 16, 2000 * 16}
	if len(enc.sizes) == 0 {
		t.Fatal("encoder was never called")
	}
	got := append([]int(nil), enc.sizes...)
	sort.Ints(got)
	for i, w := range want {
		if got[i] != w {
			t.Errorf("cluster sample counts = %v, want both clusters to hold %d samples (overlap duplicated)", got, w)
			break
		}
	}
}

func TestCLIEncoderPassesModelThroughEnv(t *testing.T) {
	t.Setenv("VP_TEST_ENCODER", `{"model":"m1","vector":[1]}`)
	t.Setenv("VP_TEST_ENV_DUMP", filepath.Join(t.TempDir(), "env.txt"))
	enc := CLIEncoder{BinaryPath: os.Args[0], ModelPath: "/models/w.onnx", ModelID: "m1"}
	if _, err := enc.Embed(context.Background(), "clip.wav"); err != nil {
		t.Fatalf("Embed: %v", err)
	}
	data, err := os.ReadFile(os.Getenv("VP_TEST_ENV_DUMP"))
	if err != nil {
		t.Fatal(err)
	}
	env := string(data)
	if !strings.Contains(env, "VOICEPRINT_MODEL=/models/w.onnx") {
		t.Errorf("env = %q, want VOICEPRINT_MODEL=/models/w.onnx", env)
	}
	if !strings.Contains(env, "VOICEPRINT_MODEL_ID=m1") {
		t.Errorf("env = %q, want VOICEPRINT_MODEL_ID=m1", env)
	}
}

func TestBuildIgnoresDudasDirectory(t *testing.T) {
	ffmpeg := requireFFmpeg(t)
	dir := t.TempDir()
	for _, sub := range []string{"ana", "dudas"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		writeClip(t, filepath.Join(dir, sub, "clip.wav"), 1)
	}
	enc := &fakeEncoder{model: "m1", byLen: func(int) []float32 { return []float32{1} }}
	gallery, _, err := Build(context.Background(), BuildOptions{DatasetDir: dir, Encoder: enc, FFmpegPath: ffmpeg})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, ok := gallery.People["dudas"]; ok {
		t.Error("gallery enrolled the dudas directory as a person")
	}
	if len(gallery.People) != 1 {
		t.Errorf("people = %v, want only ana", gallery.People)
	}
}
