package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/fernando143/patro/internal/adapter/voiceprint"
	"github.com/fernando143/patro/internal/platform/config"
	"github.com/fernando143/patro/internal/platform/logging"
)

const voiceEncoderTimeoutSeconds = 120

func runVoices(opts *cliOptions) int {
	switch opts.file {
	case "build":
		return runVoicesBuild(opts)
	case "list":
		return runVoicesList(opts)
	case "":
		fmt.Fprintln(os.Stderr, "patro: voices requires a target ('build' or 'list')")
		return 2
	default:
		fmt.Fprintf(os.Stderr, "patro: unknown voices target %q (expected 'build' or 'list')\n", opts.file)
		return 2
	}
}

func runVoicesBuild(opts *cliOptions) int {
	dataset := strings.TrimSpace(opts.dataset)
	if dataset == "" {
		fmt.Fprintln(os.Stderr, "patro: voices build requires --dataset DIR")
		return 2
	}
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

	datasetDir := config.ExpandUser(dataset)
	logging.Infof("Building voiceprint gallery from %s (encoder: %s)", datasetDir, encoderLabel(cfg.VoiceprintEncoderPath))

	gallery, report, err := voiceprint.Build(context.Background(), voiceprint.BuildOptions{
		DatasetDir: datasetDir,
		Encoder: voiceprint.CLIEncoder{
			BinaryPath: cfg.VoiceprintEncoderPath,
			ModelPath:  cfg.VoiceprintModelPath,
			Timeout:    voiceEncoderTimeoutSeconds * time.Second,
		},
		FFmpegPath: cfg.FFmpegPath,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "patro: %v\n", err)
		return 1
	}
	if err := voiceprint.Save(cfg.VoiceprintGalleryPath, gallery); err != nil {
		fmt.Fprintf(os.Stderr, "patro: cannot write %s: %v\n", cfg.VoiceprintGalleryPath, err)
		return 1
	}

	fmt.Printf("Voiceprint gallery written to %s: %d people, %d clips (model %s, %d dimensions)\n",
		cfg.VoiceprintGalleryPath, len(report.People), report.Clips, gallery.Model, gallery.Dim)
	for _, person := range report.People {
		p := gallery.People[person]
		fmt.Printf("  %-24s %d clips, %.1fs\n", person, p.Clips, p.Seconds)
	}
	for _, skipped := range report.Skipped {
		fmt.Printf("  skipped (no audio): %s\n", skipped)
	}
	return 0
}

func runVoicesList(opts *cliOptions) int {
	cfg, err := config.Load(opts.configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "patro: %v\n", err)
		return 1
	}
	gallery, err := voiceprint.Load(cfg.VoiceprintGalleryPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "patro: cannot load voiceprint gallery %s: %v\n", cfg.VoiceprintGalleryPath, err)
		return 1
	}
	names := make([]string, 0, len(gallery.People))
	for name := range gallery.People {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		fmt.Println("No voiceprints enrolled.")
		return 0
	}

	fmt.Printf("Voiceprints in %s (%d people, model %s, %d dimensions):\n",
		cfg.VoiceprintGalleryPath, len(names), gallery.Model, gallery.Dim)
	for _, name := range names {
		p := gallery.People[name]
		fmt.Printf("  %-24s %d clips, %.1fs\n", name, p.Clips, p.Seconds)
	}
	return 0
}

func encoderLabel(path string) string {
	if strings.TrimSpace(path) == "" {
		return "not configured"
	}
	return path
}
