package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/fernando143/patro/internal/app/dataset"
)

func progressEvents() []dataset.Progress {
	return []dataset.Progress{
		{Stage: dataset.StageVideoStart, Step: 1, Total: 2, Video: "a.mp4"},
		{Stage: dataset.StageVideoDone, Step: 1, Total: 2, Video: "a.mp4", Slices: 12, Dropped: 3, Elapsed: 8200 * time.Millisecond},
		{Stage: dataset.StageVideoDone, Step: 2, Total: 2, Video: "b.mp4", Slices: 4, Elapsed: 2000 * time.Millisecond},
		{Stage: dataset.StageClusterStart, Count: 16},
		{Stage: dataset.StageClusterDone, Personas: 3},
	}
}

func TestDatasetProgressPrinterPlainLines(t *testing.T) {
	var buf bytes.Buffer
	p := newDatasetProgressPrinter(&buf, false)
	for _, ev := range progressEvents() {
		p.Report(ev)
	}
	want := "[ 1/2] a.mp4  diarizing…\n" +
		"[ 1/2] a.mp4  12 slices, 3 dropped  8.2s  eta 8.2s\n" +
		"[ 2/2] b.mp4  4 slices  2.0s\n" +
		"Clustering 16 slices…\n" +
		"Found 3 personas\n"
	if got := buf.String(); got != want {
		t.Errorf("plain output = %q, want %q", got, want)
	}
}

func TestDatasetProgressPrinterTTYBar(t *testing.T) {
	var buf bytes.Buffer
	p := newDatasetProgressPrinter(&buf, true)
	for _, ev := range progressEvents() {
		p.Report(ev)
	}
	out := buf.String()
	for _, want := range []string{
		"\r[ 1/2] a.mp4  diarizing…",
		"\r██████████░░░░░░░░░░  50%  [ 1/2] a.mp4  12 slices, 3 dropped  8.2s  eta 8.2s",
		"\r████████████████████  100%  [ 2/2] b.mp4  4 slices  2.0s",
		"\nClustering 16 slices…\n",
		"Found 3 personas\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("tty output missing %q\nfull: %q", want, out)
		}
	}
}

func TestHumanDuration(t *testing.T) {
	cases := map[time.Duration]string{
		8200 * time.Millisecond:   "8.2s",
		62000 * time.Millisecond:  "1m02s",
		200000 * time.Millisecond: "3m20s",
		0:                         "0.0s",
	}
	for d, want := range cases {
		if got := humanDuration(d); got != want {
			t.Errorf("humanDuration(%v) = %q, want %q", d, got, want)
		}
	}
}
