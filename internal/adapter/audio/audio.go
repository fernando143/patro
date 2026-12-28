package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const SampleRate = 16000

type PCM struct {
	SampleRate int
	Samples    []int16
}

func Decode(ctx context.Context, ffmpegPath, inputPath string) (*PCM, error) {
	if strings.TrimSpace(ffmpegPath) == "" {
		ffmpegPath = "ffmpeg"
	}
	args := []string{
		"-v", "error", "-nostdin", "-i", inputPath,
		"-vn", "-ac", "1", "-ar", strconv.Itoa(SampleRate),
		"-f", "s16le", "pipe:1",
	}
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return nil, fmt.Errorf("decode %s: %w", filepath.Base(inputPath), err)
		}
		return nil, fmt.Errorf("decode %s: %w: %s", filepath.Base(inputPath), err, detail)
	}

	raw := stdout.Bytes()
	samples := make([]int16, len(raw)/2)
	for i := range samples {
		samples[i] = int16(binary.LittleEndian.Uint16(raw[i*2:]))
	}
	return &PCM{SampleRate: SampleRate, Samples: samples}, nil
}

func (p *PCM) DurationMs() int64 {
	if p.SampleRate <= 0 {
		return 0
	}
	return int64(len(p.Samples)) * 1000 / int64(p.SampleRate)
}

func (p *PCM) ClipMs(startMs, endMs int64) []int16 {
	start := p.index(startMs)
	end := p.index(endMs)
	if start >= len(p.Samples) || end <= start {
		return nil
	}
	return p.Samples[start:end]
}

func (p *PCM) index(ms int64) int {
	if ms <= 0 {
		return 0
	}
	i := ms * int64(p.SampleRate) / 1000
	if i > int64(len(p.Samples)) {
		return len(p.Samples)
	}
	return int(i)
}

func WriteWAV(path string, sampleRate int, samples []int16) error {
	dataSize := uint32(len(samples) * 2)
	buf := make([]byte, 0, 44+dataSize)
	buf = append(buf, wavHeader(sampleRate, dataSize)...)
	for _, s := range samples {
		buf = append(buf, byte(s), byte(s>>8))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o644)
}
