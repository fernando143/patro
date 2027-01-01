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
	out   io.Writer
	tty   bool
	total int
	done  int
	sum   time.Duration
	width int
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
		fmt.Fprintf(p.out, "Clustering %d slices…\n", ev.Count)
	case dataset.StageClusterDone:
		fmt.Fprintf(p.out, "Found %d personas\n", ev.Personas)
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
