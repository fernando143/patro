package voiceprint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Embedding struct {
	Model  string    `json:"model"`
	Vector []float32 `json:"vector"`
}

type Encoder interface {
	Embed(ctx context.Context, wavPath string) (Embedding, error)
}

type CLIEncoder struct {
	BinaryPath string
	ModelPath  string
	ModelID    string
	Timeout    time.Duration
}

func (e CLIEncoder) Embed(ctx context.Context, wavPath string) (Embedding, error) {
	binary := strings.TrimSpace(e.BinaryPath)
	if binary == "" {
		return Embedding{}, errors.New("voiceprint encoder is not configured: set voiceprint_encoder_path")
	}
	if e.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, binary, wavPath)
	if e.ModelPath != "" || e.ModelID != "" {
		env := os.Environ()
		if e.ModelPath != "" {
			env = append(env, "VOICEPRINT_MODEL="+e.ModelPath)
		}
		if e.ModelID != "" {
			env = append(env, "VOICEPRINT_MODEL_ID="+e.ModelID)
		}
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return Embedding{}, fmt.Errorf("voiceprint encoder %s: %w", binary, err)
		}
		return Embedding{}, fmt.Errorf("voiceprint encoder %s: %w: %s", binary, err, detail)
	}

	var emb Embedding
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &emb); err != nil {
		return Embedding{}, fmt.Errorf("parse voiceprint encoder output: %w", err)
	}
	if strings.TrimSpace(emb.Model) == "" {
		return Embedding{}, errors.New("voiceprint encoder returned no model signature")
	}
	if len(emb.Vector) == 0 {
		return Embedding{}, errors.New("voiceprint encoder returned an empty vector")
	}
	return emb, nil
}
