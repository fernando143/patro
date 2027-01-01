package dataset

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

	"github.com/fernando143/patro/internal/adapter/audio"
	"github.com/fernando143/patro/internal/adapter/diarize"
)

func TestTrimOverlapsRemovesSharedRegion(t *testing.T) {
	got := trimOverlaps([]diarize.Segment{
		{Start: 0, End: 3, Speaker: 0},
		{Start: 2, End: 5, Speaker: 1},
	})
	if len(got) != 2 {
		t.Fatalf("segments = %+v, want 2", got)
	}
	if got[0].End != 2 {
		t.Errorf("first segment end = %v, want 2 (the overlap must be cut)", got[0].End)
	}
	if got[1].Start != 3 {
		t.Errorf("second segment start = %v, want 3 (the overlap must be cut from both sides)", got[1].Start)
	}
}

func TestTrimOverlapsKeepsSameSpeaker(t *testing.T) {
	got := trimOverlaps([]diarize.Segment{
		{Start: 0, End: 3, Speaker: 0},
		{Start: 2, End: 5, Speaker: 0},
	})
	if len(got) != 2 || got[0].End != 3 || got[1].Start != 2 {
		t.Errorf("segments = %+v, want both kept untouched (same speaker label)", got)
	}
}

type fakeRunner struct {
	results map[string]*diarize.Result
}

func (f fakeRunner) Run(_ context.Context, wavPath string) (*diarize.Result, error) {
	for name, res := range f.results {
		if filepath.Base(name) == filepath.Base(wavPath) || name == "all" {
			return res, nil
		}
	}
	return &diarize.Result{}, nil
}

func pcmOf(seconds int) *audio.PCM {
	samples := make([]int16, audio.SampleRate*seconds)
	for i := range samples {
		samples[i] = int16(i % 1000)
	}
	return &audio.PCM{SampleRate: audio.SampleRate, Samples: samples}
}

func readManifest(t *testing.T, out string) [][]string {
	t.Helper()
	f, err := os.Open(filepath.Join(out, "manifest.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestBuildWritesPersonasAndManifest(t *testing.T) {
	out := t.TempDir()
	runner := fakeRunner{results: map[string]*diarize.Result{
		"all": {Speakers: 2, Segments: []diarize.Segment{
			{Start: 0, End: 5, Speaker: 0, Vector: []float32{1, 0}},
			{Start: 5, End: 8, Speaker: 1, Vector: []float32{0, 1}},
			{Start: 8, End: 8.5, Speaker: 1, Vector: []float32{0, 1}},
		}},
	}}
	report, err := Build(context.Background(), Options{
		Videos: []string{"/tmp/videos/reunion-uno.mkv"},
		OutDir: out,
		Runner: runner,
		Decode: func(context.Context, string) (*audio.PCM, error) { return pcmOf(10), nil },
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if report.Personas != 2 || report.Kept != 2 || report.Dropped != 1 {
		t.Errorf("report = %+v, want 2 personas, 2 kept, 1 dropped", report)
	}

	rows := readManifest(t, out)
	if len(rows) != 3 {
		t.Fatalf("manifest rows = %d, want header + 2", len(rows))
	}
	if rows[0][0] != "file" || rows[0][6] != "score" {
		t.Errorf("manifest header = %v", rows[0])
	}
	if rows[1][5] != "persona-1" || rows[2][5] != "persona-2" {
		t.Errorf("clusters = %v / %v, want persona-1 (longest, 5s) then persona-2", rows[1][5], rows[2][5])
	}
	if _, err := os.Stat(filepath.Join(out, "persona-1")); err != nil {
		t.Errorf("persona-1 directory missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "dudas")); err != nil {
		t.Errorf("dudas directory missing: %v", err)
	}
}

func TestBuildSendsAmbiguousSlicesToDudas(t *testing.T) {
	out := t.TempDir()
	runner := fakeRunner{results: map[string]*diarize.Result{
		"all": {Speakers: 2, Segments: []diarize.Segment{
			{Start: 0, End: 4, Speaker: 0, Vector: []float32{1, 0}},
			{Start: 4, End: 8, Speaker: 1, Vector: []float32{0, 1}},
			{Start: 8, End: 12, Speaker: 0, Vector: []float32{1, 1}},
		}},
	}}
	report, err := Build(context.Background(), Options{
		Videos:    []string{"/tmp/videos/reunion.mkv"},
		OutDir:    out,
		Runner:    runner,
		Decode:    func(context.Context, string) (*audio.PCM, error) { return pcmOf(14), nil },
		Ambiguity: 0.5,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if report.Doubts == 0 {
		t.Errorf("report = %+v, want at least one slice sent to dudas", report)
	}
	entries, err := os.ReadDir(filepath.Join(out, "dudas"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Error("dudas directory is empty, want the ambiguous slice")
	}
}

func TestBuildFailsWithoutVideos(t *testing.T) {
	if _, err := Build(context.Background(), Options{OutDir: t.TempDir()}); err == nil {
		t.Fatal("Build error = nil, want an error with no recordings")
	}
}

func TestBuildReplacesPreviousOutput(t *testing.T) {
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(out, "persona-9"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "persona-9", "old.wav"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := fakeRunner{results: map[string]*diarize.Result{
		"all": {Speakers: 1, Segments: []diarize.Segment{
			{Start: 0, End: 5, Speaker: 0, Vector: []float32{1, 0}},
		}},
	}}
	if _, err := Build(context.Background(), Options{
		Videos: []string{"/tmp/videos/reunion.mkv"},
		OutDir: out,
		Runner: runner,
		Decode: func(context.Context, string) (*audio.PCM, error) { return pcmOf(6), nil },
	}); err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "persona-9")); !os.IsNotExist(err) {
		t.Errorf("persona-9 survived a rebuild; --out must be replaced wholesale")
	}
	if _, err := os.Stat(filepath.Join(out, "persona-1")); err != nil {
		t.Errorf("persona-1 missing after rebuild: %v", err)
	}
}

func TestBuildFailureKeepsPreviousOutput(t *testing.T) {
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(out, "persona-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "manifest.csv"), []byte("prev"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := fakeRunner{results: map[string]*diarize.Result{
		"all": {Speakers: 1, Segments: []diarize.Segment{
			{Start: 0, End: 0.4, Speaker: 0, Vector: []float32{1, 0}},
		}},
	}}
	if _, err := Build(context.Background(), Options{
		Videos: []string{"/tmp/videos/reunion.mkv"},
		OutDir: out,
		Runner: runner,
		Decode: func(context.Context, string) (*audio.PCM, error) { return pcmOf(2), nil },
	}); err == nil {
		t.Fatal("Build error = nil, want an error when no slice survives")
	}
	if _, err := os.Stat(filepath.Join(out, "persona-1")); err != nil {
		t.Errorf("previous persona-1 was removed although the build failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "manifest.csv"))
	if err != nil || string(data) != "prev" {
		t.Errorf("previous manifest = %q (%v), want it untouched", data, err)
	}
}

func TestPaddedBoundsStayWithinNeighbours(t *testing.T) {
	segments := []diarize.Segment{
		{Start: 0, End: 5, Speaker: 0},
		{Start: 5, End: 8, Speaker: 1},
	}
	from, to := paddedBounds(segments[0], segments, 0.1)
	if from != 0 {
		t.Errorf("from = %v, want 0", from)
	}
	if to != 5 {
		t.Errorf("to = %v, want 5 (padding must not bleed into the next speaker)", to)
	}
}

func TestBuildFailsWhenARecordingFails(t *testing.T) {
	out := t.TempDir()
	if err := os.MkdirAll(filepath.Join(out, "persona-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	runner := fakeRunner{results: map[string]*diarize.Result{
		"all": {Speakers: 1, Segments: []diarize.Segment{{Start: 0, End: 5, Speaker: 0, Vector: []float32{1, 0}}}},
	}}
	calls := 0
	_, err := Build(context.Background(), Options{
		Videos: []string{"/tmp/videos/uno.mkv", "/tmp/videos/dos.mkv"},
		OutDir: out,
		Runner: runner,
		Decode: func(context.Context, string) (*audio.PCM, error) {
			calls++
			if calls == 2 {
				return nil, os.ErrInvalid
			}
			return pcmOf(6), nil
		},
	})
	if err == nil {
		t.Fatal("Build error = nil, want an error when a recording fails")
	}
	if _, err := os.Stat(filepath.Join(out, "persona-1")); err != nil {
		t.Errorf("previous dataset was replaced although a recording failed: %v", err)
	}
}

func TestBuildReportsProgressPerVideo(t *testing.T) {
	out := t.TempDir()
	runner := fakeRunner{results: map[string]*diarize.Result{
		"all": {Speakers: 1, Segments: []diarize.Segment{
			{Start: 0, End: 5, Speaker: 0, Vector: []float32{1, 0}},
			{Start: 5, End: 8, Speaker: 0, Vector: []float32{1, 0}},
		}},
	}}
	var events []Progress
	report, err := Build(context.Background(), Options{
		Videos:   []string{"/tmp/a.mp4", "/tmp/b.mp4"},
		OutDir:   out,
		Runner:   runner,
		Decode:   func(context.Context, string) (*audio.PCM, error) { return pcmOf(12), nil },
		WorkDir:  t.TempDir(),
		Progress: func(ev Progress) { events = append(events, ev) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Kept != 4 {
		t.Fatalf("kept = %d, want 4", report.Kept)
	}
	var starts, dones int
	var lastStep, lastTotal int
	for _, ev := range events {
		switch ev.Stage {
		case StageVideoStart:
			starts++
			if ev.Total != 2 || ev.Video == "" {
				t.Errorf("start event = %+v, want Total 2 and a video name", ev)
			}
			lastStep, lastTotal = ev.Step, ev.Total
		case StageVideoDone:
			dones++
			if ev.Total != 2 || ev.Step != dones || ev.Video == "" {
				t.Errorf("done event = %+v, want Step %d of 2", ev, dones)
			}
			if ev.Slices != 2 {
				t.Errorf("done event slices = %d, want 2", ev.Slices)
			}
			if lastStep != ev.Step || lastTotal != ev.Total {
				t.Errorf("done event %d/%d does not follow start %d/%d", ev.Step, ev.Total, lastStep, lastTotal)
			}
			if ev.Elapsed <= 0 {
				t.Errorf("done event elapsed = %v, want > 0", ev.Elapsed)
			}
		}
	}
	if starts != 2 || dones != 2 {
		t.Fatalf("starts = %d, dones = %d, want 2 and 2", starts, dones)
	}
	if len(events) == 0 {
		t.Fatal("no progress events reported")
	}
	var sawClusterStart, sawClusterProgress, sawClusterDone, sawWrite bool
	for _, ev := range events {
		switch ev.Stage {
		case StageClusterStart:
			sawClusterStart = true
			if ev.Count != 4 {
				t.Errorf("cluster start count = %d, want 4", ev.Count)
			}
		case StageClusterProgress:
			sawClusterProgress = true
			if ev.Total != 4 || ev.Count != report.Personas {
				t.Errorf("cluster progress = %+v, want Total 4 and Count %d", ev, report.Personas)
			}
		case StageClusterDone:
			sawClusterDone = true
			if ev.Personas != report.Personas {
				t.Errorf("cluster done personas = %d, want %d", ev.Personas, report.Personas)
			}
		case StageWriteProgress:
			sawWrite = true
			if ev.Total != 4 || ev.Step != 4 {
				t.Errorf("write progress = %+v, want final step 4 of 4", ev)
			}
		}
	}
	for name, ok := range map[string]bool{
		"cluster start":    sawClusterStart,
		"cluster progress": sawClusterProgress,
		"cluster done":     sawClusterDone,
		"write progress":   sawWrite,
	} {
		if !ok {
			t.Errorf("no %s event reported", name)
		}
	}
}
