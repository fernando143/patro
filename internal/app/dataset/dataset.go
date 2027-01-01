package dataset

import (
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fernando143/patro/internal/adapter/audio"
	"github.com/fernando143/patro/internal/adapter/diarize"
)

const (
	StageVideoStart      = "video-start"
	StageVideoDone       = "video-done"
	StageClusterStart    = "cluster-start"
	StageClusterProgress = "cluster-progress"
	StageClusterDone     = "cluster-done"
	StageWriteProgress   = "write-progress"
)

type Progress struct {
	Stage    string
	Step     int
	Total    int
	Video    string
	Slices   int
	Dropped  int
	Elapsed  time.Duration
	Count    int
	Personas int
}

type Options struct {
	Videos      []string
	OutDir      string
	Runner      diarize.Runner
	Decode      func(ctx context.Context, videoPath string) (*audio.PCM, error)
	MinDuration float64
	Threshold   float64
	Ambiguity   float64
	MarginSec   float64
	WorkDir     string
	Progress    func(Progress)
}

func emitProgress(fn func(Progress), ev Progress) {
	if fn != nil {
		fn(ev)
	}
}

type Report struct {
	Personas int
	Kept     int
	Doubts   int
	Dropped  int
}

type slice struct {
	file    string
	video   string
	start   float64
	end     float64
	speaker int
	vector  []float32
	path    string
}

func Build(ctx context.Context, opts Options) (*Report, error) {
	if len(opts.Videos) == 0 {
		return nil, fmt.Errorf("no recordings to process")
	}
	if opts.Decode == nil {
		opts.Decode = defaultDecode
	}
	if opts.MinDuration <= 0 {
		opts.MinDuration = 1.5
	}
	if opts.Threshold <= 0 {
		opts.Threshold = 0.60
	}
	if opts.Ambiguity <= 0 {
		opts.Ambiguity = 0.05
	}
	if opts.MarginSec <= 0 {
		opts.MarginSec = 0.1
	}
	parent := filepath.Dir(filepath.Clean(opts.OutDir))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	staging, err := os.MkdirTemp(parent, ".patro-dataset-")
	if err != nil {
		return nil, err
	}
	keepStaging := false
	defer func() {
		if !keepStaging {
			os.RemoveAll(staging)
		}
	}()
	workDir := opts.WorkDir
	if workDir == "" {
		workDir = staging
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, err
	}

	report := &Report{}
	var slices []slice
	seq := 0
	for videoIdx, video := range opts.Videos {
		started := time.Now()
		emitProgress(opts.Progress, Progress{
			Stage: StageVideoStart,
			Step:  videoIdx + 1,
			Total: len(opts.Videos),
			Video: filepath.Base(video),
		})
		pcm, err := opts.Decode(ctx, video)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(video), err)
		}
		wav := filepath.Join(workDir, "input.wav")
		if err := audio.WriteWAV(wav, pcm.SampleRate, pcm.Samples); err != nil {
			return nil, err
		}
		result, err := opts.Runner.Run(ctx, wav)
		os.Remove(wav)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(video), err)
		}

		segments := trimOverlaps(result.Segments)
		kept, dropped := 0, 0
		for _, seg := range segments {
			duration := seg.End - seg.Start
			if duration < opts.MinDuration {
				report.Dropped++
				dropped++
				continue
			}
			from, to := paddedBounds(seg, segments, opts.MarginSec)
			clip := pcm.ClipMs(int64(math.Round(from*1000)), int64(math.Round(to*1000)))
			if len(clip) == 0 {
				report.Dropped++
				dropped++
				continue
			}
			kept++
			seq++
			name := fmt.Sprintf("seg-%05d.wav", seq)
			path := filepath.Join(workDir, name)
			if err := audio.WriteWAV(path, pcm.SampleRate, clip); err != nil {
				return nil, err
			}
			slices = append(slices, slice{
				file:    fmt.Sprintf("%03d-%s_%07.2f_%07.2f.wav", videoIdx, sanitize(filepath.Base(video)), seg.Start, seg.End),
				video:   filepath.Base(video),
				start:   seg.Start,
				end:     seg.End,
				speaker: seg.Speaker,
				vector:  seg.Vector,
				path:    path,
			})
		}
		emitProgress(opts.Progress, Progress{
			Stage:   StageVideoDone,
			Step:    videoIdx + 1,
			Total:   len(opts.Videos),
			Video:   filepath.Base(video),
			Slices:  kept,
			Dropped: dropped,
			Elapsed: time.Since(started),
		})
	}

	if len(slices) == 0 {
		return report, fmt.Errorf("no single-voice segment survived the filters")
	}

	emitProgress(opts.Progress, Progress{Stage: StageClusterStart, Count: len(slices)})
	assignments := cluster(slices, opts.Threshold, func(remaining int) {
		emitProgress(opts.Progress, Progress{Stage: StageClusterProgress, Count: remaining, Total: len(slices)})
	})
	order := orderClusters(slices, assignments)
	emitProgress(opts.Progress, Progress{Stage: StageClusterDone, Personas: len(order)})
	centroids := clusterCentroids(slices, assignments)
	ambiguous := ambiguousSlices(slices, assignments, centroids, opts.Ambiguity)

	doubtsDir := filepath.Join(staging, "dudas")
	if err := os.RemoveAll(doubtsDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(doubtsDir, 0o755); err != nil {
		return nil, err
	}
	for rank := 0; rank < len(order); rank++ {
		dir := filepath.Join(staging, fmt.Sprintf("persona-%d", rank+1))
		if err := os.RemoveAll(dir); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}

	manifest, err := os.Create(filepath.Join(staging, "manifest.csv"))
	if err != nil {
		return nil, err
	}
	defer manifest.Close()
	writer := csv.NewWriter(manifest)
	writer.Write([]string{"file", "video", "start", "end", "duration", "cluster", "score", "margin"})
	for i, s := range slices {
		clusterIdx := order[assignments[i]]
		persona := fmt.Sprintf("persona-%d", clusterIdx+1)
		destDir := filepath.Join(staging, persona)
		if ambiguous[i] {
			destDir = doubtsDir
			report.Doubts++
		} else {
			report.Kept++
		}
		_, score, margin := scoreAgainst(s.vector, assignments[i], centroids)
		dest := filepath.Join(destDir, s.file)
		if err := moveFile(s.path, dest); err != nil {
			return nil, err
		}
		writer.Write([]string{
			filepath.Join(filepath.Base(destDir), s.file),
			s.video,
			formatFloat(s.start),
			formatFloat(s.end),
			formatFloat(s.end - s.start),
			persona,
			formatFloat(score),
			formatFloat(margin),
		})
		if (i+1)%100 == 0 || i+1 == len(slices) {
			emitProgress(opts.Progress, Progress{Stage: StageWriteProgress, Step: i + 1, Total: len(slices)})
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	if err := manifest.Close(); err != nil {
		return nil, err
	}
	backup := opts.OutDir + ".bak"
	os.RemoveAll(backup)
	hadOut := false
	if _, statErr := os.Stat(opts.OutDir); statErr == nil {
		if err := os.Rename(opts.OutDir, backup); err != nil {
			return nil, err
		}
		hadOut = true
	}
	if err := os.Rename(staging, opts.OutDir); err != nil {
		if hadOut {
			os.Rename(backup, opts.OutDir)
		}
		return nil, err
	}
	keepStaging = true
	if hadOut {
		os.RemoveAll(backup)
	}
	report.Personas = len(order)
	return report, nil
}

func defaultDecode(ctx context.Context, videoPath string) (*audio.PCM, error) {
	return audio.Decode(ctx, "ffmpeg", videoPath)
}

func trimOverlaps(segments []diarize.Segment) []diarize.Segment {
	var kept []diarize.Segment
	for i, seg := range segments {
		parts := []diarize.Segment{seg}
		for j, other := range segments {
			if i == j || other.Speaker == seg.Speaker {
				continue
			}
			parts = subtractSpan(parts, other.Start, other.End)
		}
		kept = append(kept, parts...)
	}
	return kept
}

func subtractSpan(parts []diarize.Segment, start, end float64) []diarize.Segment {
	var out []diarize.Segment
	for _, p := range parts {
		if end <= p.Start || start >= p.End {
			out = append(out, p)
			continue
		}
		if p.Start < start {
			left := p
			left.End = start
			out = append(out, left)
		}
		if p.End > end {
			right := p
			right.Start = end
			out = append(out, right)
		}
	}
	return out
}

func paddedBounds(seg diarize.Segment, all []diarize.Segment, margin float64) (float64, float64) {
	from := seg.Start - margin
	to := seg.End + margin
	for _, other := range all {
		if other.Start == seg.Start && other.End == seg.End && other.Speaker == seg.Speaker {
			continue
		}
		if other.End <= seg.Start && other.End > from {
			from = other.End
		}
		if other.Start >= seg.End && other.Start < to {
			to = other.Start
		}
	}
	if from < 0 {
		from = 0
	}
	return from, to
}

func cluster(slices []slice, threshold float64, progress func(remaining int)) []int {
	n := len(slices)
	if n == 0 {
		return nil
	}
	sums := make([][]float64, n)
	centroids := make([][]float64, n)
	active := make([]bool, n)
	parent := make([]int, n)
	for i := range slices {
		v := make([]float64, len(slices[i].vector))
		for d, x := range slices[i].vector {
			v[d] = float64(x)
		}
		sums[i] = v
		centroids[i] = normalize64(v)
		active[i] = true
		parent[i] = i
	}
	sim := make([]float64, n*n)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			s := dot(centroids[i], centroids[j])
			sim[i*n+j] = s
			sim[j*n+i] = s
		}
	}
	rowBest := func(i int) (int, float64) {
		best, bestSim := -1, math.Inf(-1)
		row := sim[i*n : i*n+n]
		for j := 0; j < n; j++ {
			if j == i || !active[j] {
				continue
			}
			if row[j] > bestSim {
				bestSim, best = row[j], j
			}
		}
		return best, bestSim
	}
	nn := make([]int, n)
	nnSim := make([]float64, n)
	for i := 0; i < n; i++ {
		nn[i], nnSim[i] = rowBest(i)
	}
	remaining := n
	merges := 0
	for {
		bestI := -1
		bestSim := threshold
		for i := 0; i < n; i++ {
			if active[i] && nn[i] >= 0 && nnSim[i] > bestSim {
				bestSim = nnSim[i]
				bestI = i
			}
		}
		if bestI < 0 {
			break
		}
		merges++
		remaining--
		if progress != nil && merges%64 == 0 {
			progress(remaining)
		}
		bestJ := nn[bestI]
		for d := range sums[bestI] {
			sums[bestI][d] += sums[bestJ][d]
		}
		centroids[bestI] = normalize64(sums[bestI])
		active[bestJ] = false
		parent[bestJ] = bestI
		for k := 0; k < n; k++ {
			if !active[k] || k == bestI {
				continue
			}
			s := dot(centroids[k], centroids[bestI])
			sim[k*n+bestI] = s
			sim[bestI*n+k] = s
		}
		nn[bestI], nnSim[bestI] = rowBest(bestI)
		for k := 0; k < n; k++ {
			if !active[k] || k == bestI {
				continue
			}
			if nn[k] == bestI || nn[k] == bestJ {
				nn[k], nnSim[k] = rowBest(k)
				continue
			}
			if s := sim[k*n+bestI]; s > nnSim[k] {
				nnSim[k], nn[k] = s, bestI
			}
		}
	}
	if progress != nil {
		progress(remaining)
	}
	assign := make([]int, n)
	for i := 0; i < n; i++ {
		root := i
		for parent[root] != root {
			root = parent[root]
		}
		parent[i] = root
		assign[i] = root
	}
	return assign
}

func centroidOf(slices []slice, members []int) []float64 {
	dim := len(slices[members[0]].vector)
	sum := make([]float64, dim)
	for _, m := range members {
		v := slices[m].vector
		for i := 0; i < dim && i < len(v); i++ {
			sum[i] += float64(v[i])
		}
	}
	for i := range sum {
		sum[i] /= float64(len(members))
	}
	return normalize64(sum)
}

func orderClusters(slices []slice, assign []int) map[int]int {
	durations := map[int]float64{}
	for i, s := range slices {
		durations[assign[i]] += s.end - s.start
	}
	type entry struct {
		id  int
		dur float64
	}
	var entries []entry
	for id, d := range durations {
		entries = append(entries, entry{id, d})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].dur > entries[j].dur })
	order := make(map[int]int, len(entries))
	for i, e := range entries {
		order[e.id] = i
	}
	return order
}

func clusterCentroids(slices []slice, assign []int) map[int][]float64 {
	groups := map[int][]int{}
	for i, a := range assign {
		groups[a] = append(groups[a], i)
	}
	out := make(map[int][]float64, len(groups))
	for id, members := range groups {
		out[id] = centroidOf(slices, members)
	}
	return out
}

func ambiguousSlices(slices []slice, assign []int, centroids map[int][]float64, margin float64) []bool {
	out := make([]bool, len(slices))
	for i := range slices {
		_, _, m := scoreAgainst(slices[i].vector, assign[i], centroids)
		out[i] = m < margin
	}
	return out
}

func scoreAgainst(vector []float32, own int, centroids map[int][]float64) (string, float64, float64) {
	normalized := normalize(vector)
	best := dot(normalized, centroids[own])
	second := -1.0
	for id, c := range centroids {
		if id == own {
			continue
		}
		if sim := dot(normalized, c); sim > second {
			second = sim
		}
	}
	margin := 1.0
	if second >= 0 {
		margin = best - second
	}
	return "", best, margin
}

func normalize(v []float32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	return normalize64(out)
}

func normalize64(v []float64) []float64 {
	var sum float64
	for _, x := range v {
		sum += x * x
	}
	if sum == 0 {
		return v
	}
	norm := math.Sqrt(sum)
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = x / norm
	}
	return out
}

func dot(a, b []float64) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	var sum float64
	for i := 0; i < n; i++ {
		sum += a[i] * b[i]
	}
	return sum
}

func sanitize(name string) string {
	name = strings.TrimSuffix(name, filepath.Ext(name))
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, name)
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', 3, 64)
}

func moveFile(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		return err
	}
	return os.Remove(from)
}
