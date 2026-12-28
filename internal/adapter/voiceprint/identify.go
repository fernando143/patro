package voiceprint

import (
	"context"
	"fmt"
	"io"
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

type SampleReader interface {
	SampleRate() int
	Read(p []int16) (int, error)
	Close() error
}

type IdentifyOptions struct {
	Samples           SampleReader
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
	if opts.Samples == nil || len(opts.Gallery.People) == 0 {
		return id, nil
	}

	minSeconds := opts.MinClusterSeconds
	if minSeconds <= 0 {
		minSeconds = DefaultMinClusterSeconds
	}

	clusters, err := writeClusters(opts)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, c := range clusters {
			os.Remove(c.wavPath)
		}
	}()

	for _, c := range clusters {
		result := SpeakerResult{Intervals: c.intervals, Seconds: c.seconds}
		if c.seconds < minSeconds {
			id.Speakers[c.speaker] = result
			continue
		}
		emb, err := opts.Encoder.Embed(ctx, c.wavPath)
		if err != nil {
			return nil, err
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
	speaker     string
	intervals   [][2]int64
	seconds     float64
	sampleCount int64
	wavPath     string
}

type segment struct {
	c     *cluster
	start int64
	end   int64
}

func writeClusters(opts IdentifyOptions) ([]*cluster, error) {
	rate := int64(opts.Samples.SampleRate())
	if rate <= 0 {
		rate = audio.SampleRate
	}

	index := map[string]*cluster{}
	var order []*cluster
	var segments []segment
	for _, u := range opts.Utterances {
		if u.End <= u.Start {
			continue
		}
		c := index[u.Speaker]
		if c == nil {
			c = &cluster{
				speaker: u.Speaker,
				wavPath: filepath.Join(opts.WorkDir, fmt.Sprintf("cluster-%d.wav", len(order))),
			}
			index[u.Speaker] = c
			order = append(order, c)
		}
		c.intervals = append(c.intervals, [2]int64{u.Start, u.End})
		segments = append(segments, segment{
			c:     c,
			start: u.Start * rate / 1000,
			end:   u.End * rate / 1000,
		})
	}
	if len(order) == 0 {
		return nil, nil
	}
	sort.SliceStable(segments, func(i, j int) bool { return segments[i].start < segments[j].start })

	writers := map[*cluster]*audio.WAVWriter{}
	created := make([]string, 0, len(order))
	closeAll := func() error {
		var firstErr error
		for _, c := range order {
			w, ok := writers[c]
			if !ok {
				continue
			}
			if err := w.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		return firstErr
	}
	cleanup := func() {
		closeAll()
		for _, path := range created {
			os.Remove(path)
		}
	}
	for _, c := range order {
		w, err := audio.NewWAVWriter(c.wavPath, int(rate))
		if err != nil {
			cleanup()
			return nil, err
		}
		writers[c] = w
		created = append(created, c.wavPath)
	}

	buf := make([]int16, 8192)
	active := make([]segment, 0, 4)
	pending := 0
	var pos int64
	for {
		n, err := opts.Samples.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			chunkEnd := pos + int64(n)
			for pending < len(segments) && segments[pending].start < chunkEnd {
				active = append(active, segments[pending])
				pending++
			}
			kept := active[:0]
			for _, seg := range active {
				if seg.end <= pos {
					continue
				}
				kept = append(kept, seg)
				from := seg.start
				if from < pos {
					from = pos
				}
				to := seg.end
				if to > chunkEnd {
					to = chunkEnd
				}
				count := int(to - from)
				if count <= 0 {
					continue
				}
				offset := int(from - pos)
				if writeErr := writers[seg.c].Write(chunk[offset : offset+count]); writeErr != nil {
					cleanup()
					return nil, writeErr
				}
				seg.c.sampleCount += int64(count)
				seg.c.seconds = float64(seg.c.sampleCount) / float64(rate)
			}
			active = kept
			pos = chunkEnd
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			cleanup()
			return nil, err
		}
	}
	if err := closeAll(); err != nil {
		cleanup()
		return nil, err
	}
	return order, nil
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
