package diarize

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type Segment struct {
	Start   float64   `json:"start"`
	End     float64   `json:"end"`
	Speaker int       `json:"speaker"`
	Vector  []float32 `json:"vector"`
}

type Result struct {
	Speakers int       `json:"speakers"`
	Segments []Segment `json:"segments"`
}

type Runner interface {
	Run(ctx context.Context, wavPath string) (*Result, error)
}

type CLIRunner struct {
	BinaryPath            string
	EmbeddingModelPath    string
	SegmentationModelPath string
	Threshold             float64
	Timeout               time.Duration
}

func (r CLIRunner) Run(ctx context.Context, wavPath string) (*Result, error) {
	binary := strings.TrimSpace(r.BinaryPath)
	if binary == "" {
		return nil, errors.New("diarizer is not configured: set diarize_path")
	}
	if r.EmbeddingModelPath == "" || r.SegmentationModelPath == "" {
		return nil, errors.New("diarizer models are not configured")
	}
	if r.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, binary, wavPath)
	env := os.Environ()
	env = append(env, "VOICEPRINT_MODEL="+r.EmbeddingModelPath)
	env = append(env, "DIARIZE_SEGMENTATION_MODEL="+r.SegmentationModelPath)
	if r.Threshold > 0 {
		env = append(env, "DIARIZE_THRESHOLD="+strconv.FormatFloat(r.Threshold, 'f', 3, 64))
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return nil, fmt.Errorf("diarizer %s: %w", binary, err)
		}
		return nil, fmt.Errorf("diarizer %s: %w: %s", binary, err, detail)
	}

	var result Result
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &result); err != nil {
		return nil, fmt.Errorf("parse diarizer output: %w", err)
	}
	return &result, nil
}
