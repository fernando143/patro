package voiceprint

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/fernando143/patro/internal/adapter/audio"
	"github.com/fernando143/patro/internal/domain/meeting"
)

const DefaultMinClusterSeconds = 3.0

type Thresholds struct {
	Match  float64
	Margin float64
}

type SpeakerResult struct {
	Person    string     `json:"person,omitempty"`
	Score     float64    `json:"score"`
	Margin    float64    `json:"margin"`
	Seconds   float64    `json:"seconds"`
	Intervals [][2]int64 `json:"intervals"`
}

type Identification struct {
	Model    string                   `json:"model"`
	Speakers map[string]SpeakerResult `json:"speakers"`
}

type IdentifyOptions struct {
	PCM               *audio.PCM
	Utterances        []meeting.Utterance
	Encoder           Encoder
	Gallery           *Gallery
	Thresholds        Thresholds
	WorkDir           string
	MinClusterSeconds float64
}

func Identify(ctx context.Context, opts IdentifyOptions) (*Identification, error) {
	if opts.Gallery == nil {
		return nil, fmt.Errorf("no voiceprint gallery")
	}
	id := &Identification{Model: opts.Gallery.Model, Speakers: map[string]SpeakerResult{}}
	if opts.PCM == nil || len(opts.Gallery.People) == 0 {
		return id, nil
	}

	minSeconds := opts.MinClusterSeconds
	if minSeconds <= 0 {
		minSeconds = DefaultMinClusterSeconds
	}

	for _, c := range groupClusters(opts.PCM, opts.Utterances) {
		result := SpeakerResult{Intervals: c.intervals, Seconds: c.seconds}
		if c.seconds < minSeconds {
			id.Speakers[c.speaker] = result
			continue
		}

		wavPath := filepath.Join(opts.WorkDir, fmt.Sprintf("cluster-%s.wav", c.speaker))
		if err := audio.WriteWAV(wavPath, opts.PCM.SampleRate, c.samples); err != nil {
			return nil, err
		}
		emb, embedErr := opts.Encoder.Embed(ctx, wavPath)
		os.Remove(wavPath)
		if embedErr != nil {
			return nil, embedErr
		}
		if emb.Model != opts.Gallery.Model {
			return nil, fmt.Errorf(
				"voiceprint model mismatch: gallery was built with %q, the encoder reports %q",
				opts.Gallery.Model, emb.Model)
		}

		person, score, margin, err := Match(emb.Vector, opts.Gallery, opts.Thresholds)
		if err != nil {
			return nil, err
		}
		result.Person = person
		result.Score = score
		result.Margin = margin
		id.Speakers[c.speaker] = result
	}
	return id, nil
}

type cluster struct {
	speaker   string
	intervals [][2]int64
	seconds   float64
	samples   []int16
}

func groupClusters(pcm *audio.PCM, utterances []meeting.Utterance) []*cluster {
	index := map[string]*cluster{}
	var order []*cluster
	for _, u := range utterances {
		if u.End <= u.Start {
			continue
		}
		clip := pcm.ClipMs(u.Start, u.End)
		if len(clip) == 0 {
			continue
		}
		c := index[u.Speaker]
		if c == nil {
			c = &cluster{speaker: u.Speaker}
			index[u.Speaker] = c
			order = append(order, c)
		}
		c.intervals = append(c.intervals, [2]int64{u.Start, u.End})
		c.samples = append(c.samples, clip...)
		c.seconds += float64(len(clip)) / float64(pcm.SampleRate)
	}
	return order
}

func Match(vector []float32, g *Gallery, th Thresholds) (string, float64, float64, error) {
	if g == nil {
		return "", 0, 0, nil
	}
	if len(vector) != g.Dim {
		return "", 0, 0, fmt.Errorf("voiceprint vector has %d dimensions, the gallery expects %d", len(vector), g.Dim)
	}
	type scored struct {
		name  string
		score float64
	}
	scores := make([]scored, 0, len(g.People))
	for name, p := range g.People {
		if len(p.Vector) != g.Dim {
			return "", 0, 0, fmt.Errorf("gallery entry %q has %d dimensions, want %d", name, len(p.Vector), g.Dim)
		}
		scores = append(scores, scored{name, cosine(vector, p.Vector)})
	}
	if len(scores) == 0 {
		return "", 0, 0, nil
	}
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].score == scores[j].score {
			return scores[i].name < scores[j].name
		}
		return scores[i].score > scores[j].score
	})

	best := scores[0]
	margin := 1.0
	if len(scores) > 1 {
		margin = best.score - scores[1].score
	}
	if best.score < th.Match || margin < th.Margin {
		return "", best.score, margin, nil
	}
	return best.name, best.score, margin, nil
}

func cosine(a, b []float32) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	var dot, na, nb float64
	for i := 0; i < n; i++ {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		na += x * x
		nb += y * y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
