package logger

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/celer-pkg/celer/internal/expr"
)

type progressBar struct {
	task         *Task
	fileSize     int64
	currentSize  int64
	lastProgress int
	startTime    time.Time
}

func NewProgressBar(op Op, name string, fileSize int64) io.Writer {
	return &progressBar{
		task:      NewProgressTask(op, name),
		fileSize:  fileSize,
		startTime: time.Now(),
	}
}

func (p *progressBar) Write(b []byte) (int, error) {
	n := len(b)
	p.currentSize += int64(n)

	// Unknown or invalid total size (e.g. chunked transfer with ContentLength=-1):
	// percentage and completion can't be computed, so just record the bytes.
	if p.fileSize <= 0 {
		return n, nil
	}

	progress := int(float64(p.currentSize*100) / float64(p.fileSize))
	if progress > p.lastProgress {
		p.lastProgress = progress

		// Calculate transfer speed.
		now := time.Now()
		elapsedSec := now.Sub(p.startTime).Seconds()
		speed := float64(0)
		if elapsedSec > 0 {
			speed = float64(p.currentSize) / elapsedSec
		}

		// Calculate ETA.
		var eta string
		if speed > 0 && p.currentSize < p.fileSize {
			remainingBytes := float64(p.fileSize - p.currentSize)
			remainingSec := remainingBytes / speed
			eta = expr.FormatDuration(int64(remainingSec))
		}

		// Format speed with appropriate units.
		speedStr := expr.FormatSize(int64(speed)) + "/s"

		// Build progress bar (20 characters width)
		barWidth := 20
		filledWidth := (progress * barWidth) / 100
		var progressBar strings.Builder
		for i := range barWidth {
			if i < filledWidth {
				progressBar.WriteString("█")
			} else {
				progressBar.WriteString("░")
			}
		}

		// Render the transfer progress in the same layout as the final status
		// line, e.g. "[-] [  Store  ]  name  [███░░] 71% · 63 MB/s · ETA 4s".
		detail := fmt.Sprintf("[%s] %d%% · %s", progressBar.String(), progress, speedStr)
		if eta != "" {
			detail += " · ETA " + eta
		}
		p.task.Progress(detail)

		if progress >= 100 {
			totalSec := time.Since(p.startTime).Seconds()
			p.task.Complete("", expr.FormatSize(p.fileSize), expr.FormatDuration(int64(totalSec)))
		}
	}

	return n, nil
}
