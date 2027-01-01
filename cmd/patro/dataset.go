package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fernando143/patro/internal/adapter/audio"
	"github.com/fernando143/patro/internal/adapter/diarize"
	"github.com/fernando143/patro/internal/app/dataset"
	"github.com/fernando143/patro/internal/platform/config"
	"github.com/fernando143/patro/internal/platform/logging"
)

const datasetDiarizeTimeoutSeconds = 900

func runDataset(opts *cliOptions) int {
	switch opts.file {
	case "build":
		return runDatasetBuild(opts)
	case "":
		fmt.Fprintln(os.Stderr, "patro: dataset requires a target ('build')")
		return 2
	default:
		fmt.Fprintf(os.Stderr, "patro: unknown dataset target %q (expected 'build')\n", opts.file)
		return 2
	}
}

func runDatasetBuild(opts *cliOptions) int {
	cfg, err := config.Load(opts.configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "patro: %v\n", err)
		return 1
	}
	if err := logging.Init(cfg.LogFile()); err != nil {
		fmt.Fprintf(os.Stderr, "patro: cannot open log file %s: %v\n", cfg.LogFile(), err)
		return 1
	}
	defer logging.Close()

	inbox := cfg.Inbox
	if strings.TrimSpace(opts.inbox) != "" {
		inbox = config.ExpandUser(opts.inbox)
	}
	videos, err := collectVideos(inbox, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "patro: cannot scan %s: %v\n", inbox, err)
		return 1
	}
	if len(videos) == 0 {
		fmt.Fprintf(os.Stderr, "patro: no recordings found in %s\n", inbox)
		return 1
	}

	outDir := strings.TrimSpace(opts.out)
	if outDir == "" {
		outDir = "~/voice-dataset"
	}
	outDir = config.ExpandUser(outDir)
	if err := checkOutDir(outDir, inbox, cfg.Library); err != nil {
		fmt.Fprintf(os.Stderr, "patro: %v\n", err)
		return 1
	}

	logging.Infof("Building voice dataset from %d recordings in %s (diarizer: %s)", len(videos), inbox, cfg.DiarizePath)

	runner := diarize.CLIRunner{
		BinaryPath:            cfg.DiarizePath,
		EmbeddingModelPath:    cfg.VoiceprintModelPath,
		SegmentationModelPath: cfg.DiarizeSegmentationModel,
		Timeout:               datasetDiarizeTimeoutSeconds * time.Second,
	}
	progress := newDatasetProgressPrinter(os.Stdout, stdoutIsTerminal())
	report, err := dataset.Build(context.Background(), dataset.Options{
		Videos: videos,
		OutDir: outDir,
		Runner: runner,
		Decode: func(ctx context.Context, path string) (*audio.PCM, error) {
			return audio.Decode(ctx, cfg.FFmpegPath, path)
		},
		Threshold: cfg.VoiceDatasetThreshold,
		Progress:  progress.Report,
	})
	progress.Finish()
	if err != nil {
		fmt.Fprintf(os.Stderr, "patro: %v\n", err)
		return 1
	}
	fmt.Printf("Voice dataset written to %s: %d personas, %d slices, %d in dudas, %d dropped\n",
		outDir, report.Personas, report.Kept, report.Doubts, report.Dropped)
	return 0
}

func collectVideos(dir string, cfg *config.Config) ([]string, error) {
	var videos []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if cfg.IsVideo(path) {
			videos = append(videos, path)
		}
		return nil
	})
	return videos, err
}

func checkOutDir(outDir, inbox, library string) error {
	outAbs, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	for _, protected := range []struct {
		name string
		path string
	}{
		{"the inbox", inbox},
		{"the knowledge library", library},
	} {
		pAbs, err := filepath.Abs(protected.path)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(pAbs, outAbs)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return fmt.Errorf("--out %s is inside %s (%s); choose a directory outside it", outDir, protected.name, protected.path)
		}
	}
	return nil
}
