package voiceprint

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fernando143/patro/internal/adapter/audio"
)

const galleryVersion = 1

var audioExtensions = map[string]bool{
	".wav": true, ".mp3": true, ".m4a": true, ".aac": true, ".flac": true,
	".ogg": true, ".opus": true, ".mkv": true, ".mp4": true, ".mov": true,
	".webm": true,
}

type Person struct {
	Vector  []float32 `json:"vector"`
	Clips   int       `json:"clips"`
	Seconds float64   `json:"seconds"`
	Updated string    `json:"updated,omitempty"`
}

type Gallery struct {
	Version int               `json:"version"`
	Model   string            `json:"model"`
	Dim     int               `json:"dim"`
	People  map[string]Person `json:"people"`
}

type BuildOptions struct {
	DatasetDir string
	Encoder    Encoder
	FFmpegPath string
	Now        func() time.Time
}

type BuildReport struct {
	People  []string
	Clips   int
	Skipped []string
}

func Load(path string) (*Gallery, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var g Gallery
	if err := json.Unmarshal(data, &g); err != nil {
		return nil, fmt.Errorf("parse voiceprint gallery %s: %w", path, err)
	}
	if g.People == nil {
		g.People = map[string]Person{}
	}
	return &g, nil
}

func Save(path string, g *Gallery) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func Build(ctx context.Context, opts BuildOptions) (*Gallery, BuildReport, error) {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	entries, err := os.ReadDir(opts.DatasetDir)
	if err != nil {
		return nil, BuildReport{}, fmt.Errorf("read dataset %s: %w", opts.DatasetDir, err)
	}

	workDir, err := os.MkdirTemp("", "patro-voiceprints-*")
	if err != nil {
		return nil, BuildReport{}, err
	}
	defer os.RemoveAll(workDir)

	gallery := &Gallery{Version: galleryVersion, People: map[string]Person{}}
	report := BuildReport{}

	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || strings.EqualFold(entry.Name(), "dudas") {
			continue
		}
		person := entry.Name()
		personDir := filepath.Join(opts.DatasetDir, person)
		clips, err := audioFiles(personDir)
		if err != nil {
			return nil, report, err
		}
		if len(clips) == 0 {
			report.Skipped = append(report.Skipped, person)
			continue
		}

		var sum []float64
		count := 0
		seconds := 0.0
		for _, clip := range clips {
			emb, clipSeconds, err := embedClip(ctx, opts, clip, workDir)
			if err != nil {
				return nil, report, err
			}
			if gallery.Model == "" {
				gallery.Model = emb.Model
				gallery.Dim = len(emb.Vector)
			}
			if emb.Model != gallery.Model {
				return nil, report, fmt.Errorf(
					"%s: encoder reported model %q, the gallery is being built with %q",
					clip, emb.Model, gallery.Model)
			}
			if len(emb.Vector) != gallery.Dim {
				return nil, report, fmt.Errorf(
					"%s: encoder returned %d dimensions, the gallery is being built with %d",
					clip, len(emb.Vector), gallery.Dim)
			}
			if sum == nil {
				sum = make([]float64, gallery.Dim)
			}
			for i, v := range emb.Vector {
				sum[i] += float64(v)
			}
			count++
			seconds += clipSeconds
		}

		vector := make([]float32, gallery.Dim)
		for i := range vector {
			vector[i] = float32(sum[i] / float64(count))
		}
		gallery.People[person] = Person{
			Vector:  vector,
			Clips:   count,
			Seconds: seconds,
			Updated: now().UTC().Format(time.RFC3339),
		}
		report.People = append(report.People, person)
		report.Clips += count
	}

	if len(gallery.People) == 0 {
		return nil, report, fmt.Errorf("no person directory with audio found in %s", opts.DatasetDir)
	}
	sort.Strings(report.People)
	return gallery, report, nil
}

func audioFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if audioExtensions[strings.ToLower(filepath.Ext(entry.Name()))] {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

func embedClip(ctx context.Context, opts BuildOptions, clipPath, workDir string) (Embedding, float64, error) {
	pcm, err := audio.Decode(ctx, opts.FFmpegPath, clipPath)
	if err != nil {
		return Embedding{}, 0, err
	}
	if len(pcm.Samples) == 0 {
		return Embedding{}, 0, fmt.Errorf("%s: decoded audio is empty", clipPath)
	}
	wavPath := filepath.Join(workDir, "clip.wav")
	if err := audio.WriteWAV(wavPath, pcm.SampleRate, pcm.Samples); err != nil {
		return Embedding{}, 0, err
	}
	defer os.Remove(wavPath)

	emb, err := opts.Encoder.Embed(ctx, wavPath)
	if err != nil {
		return Embedding{}, 0, fmt.Errorf("%s: %w", clipPath, err)
	}
	return emb, float64(pcm.DurationMs()) / 1000, nil
}
