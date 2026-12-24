package services

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"
)

// The browser shows at most 5000 lines, which leaves room for new ones
const maxLogLines = 4000

// StreamContainerLogs writes the log of a period to w, or the last 1000 lines without one.
// Then it goes on with new lines, also after a restart, until ctx ends or the period is over.
func (cs *ContainerServices) StreamContainerLogs(ctx context.Context, id string, period *dto.Period, w io.Writer) error {
	now := time.Now()
	options := container.LogsOptions{Timestamps: true, Tail: "1000", Until: logTime(now)}
	if period != nil {
		options.Tail, options.Since = "", logTime(period.From)
		if !period.Follow {
			options.Until = logTime(period.To)
		}
	}

	var last lastLines
	if err := cs.copyLogs(ctx, id, options, &last); err != nil {
		return err
	}
	if last.dropped {
		fmt.Fprintf(w, "Only the last %d lines of this period are shown here, Download has all of them.\n", maxLogLines)
	}
	if _, err := w.Write(last.bytes()); err != nil {
		return err
	}
	if f, ok := w.(http.Flusher); ok {
		f.Flush() // tells the browser that it has everything so far, even if that is nothing
	}

	for period == nil || period.Follow {
		if err := cs.copyLogs(ctx, id, container.LogsOptions{Timestamps: true, Follow: true, Since: logTime(now)}, w); err != nil {
			return err
		}

		// The container stopped: wait for it to log again
		now = time.Now()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil
}

// DownloadContainerLogs writes every line of a period to w, or the whole log without one.
func (cs *ContainerServices) DownloadContainerLogs(ctx context.Context, id string, period *dto.Period, w io.Writer) error {
	options := container.LogsOptions{}
	if period != nil {
		options.Since, options.Until = logTime(period.From), logTime(period.To)
	}
	return cs.copyLogs(ctx, id, options, w)
}

func (cs *ContainerServices) copyLogs(ctx context.Context, id string, options container.LogsOptions, w io.Writer) error {
	info, err := cs.cli.ContainerInspect(ctx, id)
	if err != nil {
		return err
	}

	options.ShowStdout, options.ShowStderr = true, true
	logs, err := cs.cli.ContainerLogs(ctx, id, options)
	if err != nil {
		return err
	}
	defer logs.Close()

	// Containers with a TTY send plain text, others multiplex stdout/stderr
	if info.Config.Tty {
		_, err = io.Copy(w, logs)
	} else {
		_, err = stdcopy.StdCopy(w, w, logs)
	}
	return err
}

func logTime(t time.Time) string {
	return t.Format(time.RFC3339Nano)
}

// lastLines remembers only the last maxLogLines lines written to it.
type lastLines struct {
	lines   [][]byte
	rest    []byte
	dropped bool
}

func (l *lastLines) Write(b []byte) (int, error) {
	l.rest = append(l.rest, b...)
	for {
		i := bytes.IndexByte(l.rest, '\n')
		if i < 0 {
			break
		}
		l.lines = append(l.lines, bytes.Clone(l.rest[:i+1]))
		l.rest = l.rest[i+1:]
	}
	if len(l.lines) > 2*maxLogLines {
		l.trim()
	}
	return len(b), nil
}

func (l *lastLines) trim() {
	if extra := len(l.lines) - maxLogLines; extra > 0 {
		l.lines, l.dropped = append([][]byte{}, l.lines[extra:]...), true
	}
}

func (l *lastLines) bytes() []byte {
	l.trim()
	return append(bytes.Join(l.lines, nil), l.rest...)
}
