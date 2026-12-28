package diarize

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if out := os.Getenv("VP_TEST_DIARIZER"); out != "" {
		if dump := os.Getenv("VP_TEST_ENV_DUMP"); dump != "" {
			os.WriteFile(dump, []byte(os.Getenv("VP_TEST_ENV")), 0o644)
		}
		fmt.Print(out)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCLIRunnerParsesSegments(t *testing.T) {
	t.Setenv("VP_TEST_DIARIZER", `{"speakers":2,"segments":[{"start":1.5,"end":3.0,"speaker":0,"vector":[0.5,-0.5]}]}`)
	r := CLIRunner{BinaryPath: os.Args[0], EmbeddingModelPath: "emb.onnx", SegmentationModelPath: "seg.onnx", Threshold: 0.6, Timeout: 5 * time.Second}
	got, err := r.Run(context.Background(), "meeting.wav")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got.Speakers != 2 || len(got.Segments) != 1 {
		t.Fatalf("result = %+v, want 2 speakers and 1 segment", got)
	}
	seg := got.Segments[0]
	if seg.Start != 1.5 || seg.End != 3.0 || seg.Speaker != 0 || len(seg.Vector) != 2 {
		t.Errorf("segment = %+v, want 1.5..3.0 speaker 0 with a 2-dim vector", seg)
	}
}

func TestCLIRunnerRequiresBinaryAndModels(t *testing.T) {
	if _, err := (CLIRunner{}).Run(context.Background(), "x.wav"); err == nil {
		t.Fatal("Run error = nil, want an error when the diarizer is not configured")
	}
	r := CLIRunner{BinaryPath: os.Args[0], EmbeddingModelPath: "emb.onnx"}
	if _, err := r.Run(context.Background(), "x.wav"); err == nil {
		t.Fatal("Run error = nil, want an error when the segmentation model is missing")
	}
}

func TestCLIRunnerRejectsGarbage(t *testing.T) {
	t.Setenv("VP_TEST_DIARIZER", "not json")
	r := CLIRunner{BinaryPath: os.Args[0], EmbeddingModelPath: "e", SegmentationModelPath: "s"}
	if _, err := r.Run(context.Background(), "x.wav"); err == nil {
		t.Fatal("Run error = nil, want an error for non-JSON output")
	}
}

func TestCLIRunnerMissingBinary(t *testing.T) {
	r := CLIRunner{BinaryPath: filepath.Join(t.TempDir(), "nope"), EmbeddingModelPath: "e", SegmentationModelPath: "s"}
	if _, err := r.Run(context.Background(), "x.wav"); err == nil {
		t.Fatal("Run error = nil, want an error when the binary is missing")
	}
}
