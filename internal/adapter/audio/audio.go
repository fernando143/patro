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
	dataSize := len(samples) * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(buf[44+i*2:46+i*2], uint16(s))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0o644)
}
