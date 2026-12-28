package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type Stream struct {
	rate    int
	pipe    io.ReadCloser
	cmd     *exec.Cmd
	stderr  bytes.Buffer
	pending []byte
	err     error
}

func Open(ctx context.Context, ffmpegPath, inputPath string) (*Stream, error) {
	if strings.TrimSpace(ffmpegPath) == "" {
		ffmpegPath = "ffmpeg"
	}
	args := []string{
		"-v", "error", "-nostdin", "-i", inputPath,
		"-vn", "-ac", "1", "-ar", strconv.Itoa(SampleRate),
		"-f", "s16le", "pipe:1",
	}
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	stderr := &bytes.Buffer{}
	cmd.Stderr = stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", filepath.Base(inputPath), err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("decode %s: %w", filepath.Base(inputPath), err)
	}
	return &Stream{rate: SampleRate, pipe: pipe, cmd: cmd, stderr: *stderr}, nil
}

func (s *Stream) SampleRate() int {
	return s.rate
}

func (s *Stream) Read(p []int16) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	want := len(p) * 2
	for len(s.pending) < want && s.err == nil {
		chunk := make([]byte, want-len(s.pending))
		n, err := s.pipe.Read(chunk)
		if n > 0 {
			s.pending = append(s.pending, chunk[:n]...)
		}
		if err != nil {
			s.err = err
		}
		if n == 0 && err == nil {
			break
		}
	}
	n := len(s.pending) / 2
	if n > len(p) {
		n = len(p)
	}
	for i := 0; i < n; i++ {
		p[i] = int16(binary.LittleEndian.Uint16(s.pending[i*2:]))
	}
	s.pending = s.pending[n*2:]
	if n == 0 && s.err != nil {
		return 0, s.err
	}
	return n, nil
}

func (s *Stream) Close() error {
	if s.pipe != nil {
		s.pipe.Close()
	}
	if s.cmd == nil {
		return nil
	}
	if err := s.cmd.Wait(); err != nil {
		detail := strings.TrimSpace(s.stderr.String())
		if detail == "" {
			return fmt.Errorf("decode: %w", err)
		}
		return fmt.Errorf("decode: %w: %s", err, detail)
	}
	return nil
}

type WAVWriter struct {
	file       *os.File
	sampleRate int
	dataBytes  uint32
}

func NewWAVWriter(path string, sampleRate int) (*WAVWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if _, err := file.Write(wavHeader(sampleRate, 0)); err != nil {
		file.Close()
		return nil, err
	}
	return &WAVWriter{file: file, sampleRate: sampleRate}, nil
}

func (w *WAVWriter) Write(samples []int16) error {
	if len(samples) == 0 {
		return nil
	}
	buf := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(s))
	}
	if _, err := w.file.Write(buf); err != nil {
		return err
	}
	w.dataBytes += uint32(len(buf))
	return nil
}

func (w *WAVWriter) Close() error {
	if _, err := w.file.Seek(0, io.SeekStart); err != nil {
		w.file.Close()
		return err
	}
	if _, err := w.file.Write(wavHeader(w.sampleRate, w.dataBytes)); err != nil {
		w.file.Close()
		return err
	}
	return w.file.Close()
}

func wavHeader(sampleRate int, dataSize uint32) []byte {
	buf := make([]byte, 44)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], 36+dataSize)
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
	binary.LittleEndian.PutUint32(buf[40:44], dataSize)
	return buf
}
