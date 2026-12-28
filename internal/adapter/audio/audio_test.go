package audio

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPCMClipMs(t *testing.T) {
	p := &PCM{SampleRate: 16000, Samples: make([]int16, 16000*3)}
	for i := range p.Samples {
		p.Samples[i] = int16(i % 1000)
	}

	tests := []struct {
		name      string
		startMs   int64
		endMs     int64
		wantLen   int
		wantFirst int16
	}{
		{"first 500ms", 0, 500, 8000, 0},
		{"from 1s to 1.5s", 1000, 1500, 8000, 0},
		{"clamps past the end", 2500, 9000, 8000, 0},
		{"empty when start is past the end", 5000, 6000, 0, 0},
		{"empty when end precedes start", 1000, 500, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := p.ClipMs(tt.startMs, tt.endMs)
			if len(got) != tt.wantLen {
				t.Fatalf("len = %d, want %d", len(got), tt.wantLen)
			}
			if tt.wantLen > 0 {
				want := p.Samples[tt.startMs*16]
				if got[0] != want {
					t.Errorf("first sample = %d, want %d", got[0], want)
				}
			}
		})
	}
}

func TestPCMClipMsClampsNegativeStart(t *testing.T) {
	p := &PCM{SampleRate: 16000, Samples: []int16{1, 2, 3, 4, 5, 6, 7, 8}}
	got := p.ClipMs(-100, 1)
	if len(got) == 0 || got[0] != 1 {
		t.Errorf("ClipMs(-100, 1) = %v, want a clip starting at the first sample", got)
	}
}

func TestDurationMs(t *testing.T) {
	p := &PCM{SampleRate: 16000, Samples: make([]int16, 16000*2)}
	if got := p.DurationMs(); got != 2000 {
		t.Errorf("DurationMs() = %d, want 2000", got)
	}
}

func TestWriteWAVRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cluster.wav")
	samples := []int16{0, 1, -1, 32767, -32768}
	if err := WriteWAV(path, 16000, samples); err != nil {
		t.Fatalf("WriteWAV: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 44+len(samples)*2 {
		t.Fatalf("file length = %d, want %d", len(data), 44+len(samples)*2)
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		t.Errorf("header = %q, want RIFF/WAVE", data[0:12])
	}
	if got := binary.LittleEndian.Uint16(data[22:24]); got != 1 {
		t.Errorf("channels = %d, want 1", got)
	}
	if got := binary.LittleEndian.Uint32(data[24:28]); got != 16000 {
		t.Errorf("sample rate = %d, want 16000", got)
	}
	if got := binary.LittleEndian.Uint16(data[34:36]); got != 16 {
		t.Errorf("bits per sample = %d, want 16", got)
	}
	if got := binary.LittleEndian.Uint32(data[40:44]); got != uint32(len(samples)*2) {
		t.Errorf("data size = %d, want %d", got, len(samples)*2)
	}
	for i, want := range samples {
		got := int16(binary.LittleEndian.Uint16(data[44+i*2 : 46+i*2]))
		if got != want {
			t.Fatalf("sample %d = %d, want %d", i, got, want)
		}
	}
}

func TestDecodeMissingInputFails(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.mkv")
	if _, err := Decode(context.Background(), "ffmpeg", missing); err == nil {
		t.Fatal("Decode error = nil, want an error for a missing input file")
	}
}

func TestDecodeUnknownBinaryFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.wav")
	if err := WriteWAV(p, 16000, []int16{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(context.Background(), filepath.Join(t.TempDir(), "no-such-ffmpeg"), p); err == nil {
		t.Fatal("Decode error = nil, want an error when the ffmpeg binary is absent")
	}
}

func TestDecodeProduces16kMonoPCM(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}

	src := filepath.Join(t.TempDir(), "tone.wav")
	samples := make([]int16, 16000)
	for i := range samples {
		samples[i] = int16(3000 * (1 - 2*(i%2)))
	}
	if err := WriteWAV(src, 16000, samples); err != nil {
		t.Fatal(err)
	}

	p, err := Decode(context.Background(), ffmpeg, src)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if p.SampleRate != 16000 {
		t.Errorf("SampleRate = %d, want 16000", p.SampleRate)
	}
	if got := len(p.Samples); got != len(samples) {
		t.Errorf("len(Samples) = %d, want %d", got, len(samples))
	}
	if got := p.Samples[100]; got != samples[100] {
		t.Errorf("sample 100 = %d, want %d", got, samples[100])
	}
}

func TestWAVWriterPatchesHeaderOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cluster.wav")
	w, err := NewWAVWriter(path, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]int16{5, 6, 7}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]int16{8, 9}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 44+5*2 {
		t.Fatalf("file length = %d, want %d", len(data), 44+5*2)
	}
	if string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		t.Errorf("header = %q, want RIFF/WAVE", data[0:12])
	}
	if got := binary.LittleEndian.Uint32(data[40:44]); got != 10 {
		t.Errorf("data size = %d, want 10", got)
	}
	for i, want := range []int16{5, 6, 7, 8, 9} {
		if got := int16(binary.LittleEndian.Uint16(data[44+i*2 : 46+i*2])); got != want {
			t.Errorf("sample %d = %d, want %d", i, got, want)
		}
	}
}

func TestStreamReadsEverySampleAcrossBufferBoundaries(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	src := filepath.Join(t.TempDir(), "pattern.wav")
	samples := make([]int16, 1000)
	for i := range samples {
		samples[i] = int16(i % 97)
	}
	if err := WriteWAV(src, 16000, samples); err != nil {
		t.Fatal(err)
	}

	stream, err := Open(context.Background(), ffmpeg, src)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var got []int16
	buf := make([]int16, 7)
	for {
		n, err := stream.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			break
		}
	}
	if len(got) != len(samples) {
		t.Fatalf("read %d samples, want %d", len(got), len(samples))
	}
	for i := range samples {
		if got[i] != samples[i] {
			t.Fatalf("sample %d = %d, want %d", i, got[i], samples[i])
		}
	}
}

func TestStreamCloseReportsDecodeFailure(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	stream, err := Open(context.Background(), ffmpeg, filepath.Join(t.TempDir(), "nope.mkv"))
	if err != nil {
		return
	}
	buf := make([]int16, 16)
	for {
		if _, readErr := stream.Read(buf); readErr != nil {
			break
		}
	}
	if err := stream.Close(); err == nil {
		t.Fatal("Stream.Close error = nil, want an error when ffmpeg failed")
	}
}

func TestStreamCloseIncludesFFmpegDiagnostics(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	missing := filepath.Join(t.TempDir(), "nope.mkv")
	stream, openErr := Open(context.Background(), ffmpeg, missing)
	if openErr != nil {
		if !strings.Contains(openErr.Error(), "nope.mkv") && !strings.Contains(openErr.Error(), "No such file") {
			t.Errorf("Open error = %v, want ffmpeg's diagnostic to surface", openErr)
		}
		return
	}
	buf := make([]int16, 16)
	for {
		if _, readErr := stream.Read(buf); readErr != nil {
			break
		}
	}
	closeErr := stream.Close()
	if closeErr == nil {
		t.Fatal("Stream.Close error = nil, want an error when ffmpeg failed")
	}
	if !strings.Contains(closeErr.Error(), "No such file") {
		t.Errorf("Close error = %v, want ffmpeg's stderr detail", closeErr)
	}
}
