package transcriber

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/AssemblyAI/assemblyai-go-sdk"
)

// Transcribe has no injection seam for the AssemblyAI client, so it can only
// be unit-tested up to the point where it would talk to the network. The
// file-open failure happens before any request is made, so it is the one
// path reachable here without a real API call.
func TestTranscribeMissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.mkv")

	_, err := Transcribe(context.Background(), missing, "irrelevant-key")
	if err == nil {
		t.Fatal("Transcribe error = nil, want error when the video file does not exist")
	}
}

func TestDerefStr(t *testing.T) {
	if got := derefStr(nil); got != "" {
		t.Errorf("derefStr(nil) = %q, want %q", got, "")
	}
	s := "hello"
	if got := derefStr(&s); got != "hello" {
		t.Errorf("derefStr(&%q) = %q, want %q", s, got, "hello")
	}
}

func TestDerefInt64(t *testing.T) {
	if got := derefInt64(nil); got != 0 {
		t.Errorf("derefInt64(nil) = %d, want 0", got)
	}
	n := int64(42)
	if got := derefInt64(&n); got != 42 {
		t.Errorf("derefInt64(&%d) = %d, want 42", n, got)
	}
}

func TestMapUtterancesKeepsTimestamps(t *testing.T) {
	start, end := int64(1200), int64(8400)
	speaker, text := "A", "hello there"

	got := mapUtterances([]assemblyai.TranscriptUtterance{
		{Speaker: &speaker, Text: &text, Start: &start, End: &end},
		{Text: &text},
	})

	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Speaker != "A" || got[0].Text != "hello there" {
		t.Errorf("utterance 0 = %+v, want speaker A and text %q", got[0], "hello there")
	}
	if got[0].Start != 1200 || got[0].End != 8400 {
		t.Errorf("utterance 0 timestamps = %d..%d, want 1200..8400", got[0].Start, got[0].End)
	}
	if got[1].Speaker != "?" {
		t.Errorf("utterance 1 speaker = %q, want %q when the SDK omits it", got[1].Speaker, "?")
	}
	if got[1].Start != 0 || got[1].End != 0 {
		t.Errorf("utterance 1 timestamps = %d..%d, want 0..0 when the SDK omits them", got[1].Start, got[1].End)
	}
}
