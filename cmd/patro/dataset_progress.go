package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fernando143/patro/internal/app/dataset"
)

const (
	progressBarWidth  = 20
	progressNameLimit = 34
)

type datasetProgressPrinter struct {
	out        io.Writer
	tty        bool
	total      int
	done       int
	sum        time.Duration
	width      int
	phase      string
	phaseStart time.Time
	lastPlain  time.Time
}

func newDatasetProgressPrinter(out io.Writer, tty bool) *datasetProgressPrinter {
	return &datasetProgressPrinter{out: out, tty: tty}
}

func (p *datasetProgressPrinter) Report(ev dataset.Progress) {
	switch ev.Stage {
	case dataset.StageVideoStart:
		if p.tty {
			p.line(fmt.Sprintf("[%2d/%d] %s  diarizing…", ev.Step, ev.Total, shortName(ev.Video)))
		} else {
			fmt.Fprintf(p.out, "[%2d/%d] %s  diarizing…\n", ev.Step, ev.Total, shortName(ev.Video))
		}
	case dataset.StageVideoDone:
		p.total = ev.Total
		p.done = ev.Step
		p.sum += ev.Elapsed
		line := fmt.Sprintf("[%2d/%d] %s  %d slices", ev.Step, ev.Total, shortName(ev.Video), ev.Slices)
		if ev.Dropped > 0 {
			line += fmt.Sprintf(", %d dropped", ev.Dropped)
		}
		line += "  " + humanDuration(ev.Elapsed)
		if eta := p.eta(); eta > 0 {
			line += "  eta " + humanDuration(eta)
		}
		if p.tty {
			p.line(fmt.Sprintf("%s  %s", progressBar(ev.Step, ev.Total), line))
		} else {
			fmt.Fprintln(p.out, line)
		}
	case dataset.StageClusterStart:
		p.finish()
		p.beginPhase("cluster")
		p.lastPlain = time.Time{}
		fmt.Fprintf(p.out, "Clustering %d slices…\n", ev.Count)
	case dataset.StageClusterProgress:
		p.beginPhase("cluster")
		p.phaseLine(p.clusterLine(ev))
	case dataset.StageClusterDone:
		p.finish()
		fmt.Fprintf(p.out, "Found %d personas\n", ev.Personas)
	case dataset.StageWriteProgress:
		p.beginPhase("write")
		p.phaseLine(p.writeLine(ev))
	}
}

func (p *datasetProgressPrinter) beginPhase(name string) {
	if p.phase != name {
		p.phase = name
		p.phaseStart = time.Now()
	}
}

func (p *datasetProgressPrinter) clusterLine(ev dataset.Progress) string {
	done := ev.Total - ev.Count
	pct := 0
	if ev.Total > 0 {
		pct = done * 100 / ev.Total
	}
	line := fmt.Sprintf("  %d/%d merged  %d left  %d%%", done, ev.Total, ev.Count, pct)
	line += p.phaseSuffix(done, ev.Count)
	return line
}

func (p *datasetProgressPrinter) writeLine(ev dataset.Progress) string {
	pct := 0
	if ev.Total > 0 {
		pct = ev.Step * 100 / ev.Total
	}
	line := fmt.Sprintf("  writing %d/%d slices  %d%%", ev.Step, ev.Total, pct)
	line += p.phaseSuffix(ev.Step, ev.Total-ev.Step)
	return line
}

func (p *datasetProgressPrinter) phaseSuffix(done, pending int) string {
	if done <= 0 || pending <= 0 || p.phaseStart.IsZero() {
		return ""
	}
	elapsed := time.Since(p.phaseStart)
	if elapsed < time.Second {
		return ""
	}
	per := elapsed / time.Duration(done)
	return "  " + humanDuration(elapsed) + "  eta " + humanDuration(per*time.Duration(pending))
}

func (p *datasetProgressPrinter) phaseLine(s string) {
	if p.tty {
		p.line(s)
		return
	}
	if p.lastPlain.IsZero() || time.Since(p.lastPlain) >= 2*time.Second {
		p.lastPlain = time.Now()
		fmt.Fprintln(p.out, strings.TrimPrefix(s, "  "))
	}
}

func (p *datasetProgressPrinter) eta() time.Duration {
	if p.done == 0 || p.total <= p.done {
		return 0
	}
	avg := p.sum / time.Duration(p.done)
	return avg * time.Duration(p.total-p.done)
}

func (p *datasetProgressPrinter) line(s string) {
	pad := ""
	if n := p.width - utf8.RuneCountInString(s); n > 0 {
		pad = strings.Repeat(" ", n)
	}
	fmt.Fprintf(p.out, "\r%s%s", s, pad)
	p.width = utf8.RuneCountInString(s)
}

func (p *datasetProgressPrinter) Finish() {
	p.finish()
}

func (p *datasetProgressPrinter) finish() {
	if p.width > 0 {
		fmt.Fprintln(p.out)
		p.width = 0
	}
}

func progressBar(done, total int) string {
	filled := 0
	pct := 0
	if total > 0 {
		filled = done * progressBarWidth / total
		pct = done * 100 / total
	}
	if filled < 0 {
		filled = 0
	}
	if filled > progressBarWidth {
		filled = progressBarWidth
	}
	return fmt.Sprintf("%s%s  %d%%", strings.Repeat("█", filled), strings.Repeat("░", progressBarWidth-filled), pct)
}

func shortName(name string) string {
	r := []rune(name)
	if len(r) <= progressNameLimit {
		return name
	}
	return string(r[:progressNameLimit-1]) + "…"
}

func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	total := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%dm%02ds", total/60, total%60)
}

func stdoutIsTerminal() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
