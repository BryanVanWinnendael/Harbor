package handlers

import (
	"fmt"
	"strings"

	"github.com/BryanVanWinnendael/Harbor/services"
	"github.com/labstack/echo/v4"
)

// flushWriter sends every write to the browser right away.
type flushWriter struct{ *echo.Response }

func (w flushWriter) Write(b []byte) (int, error) {
	n, err := w.Response.Write(b)
	w.Flush()
	return n, err
}

// newTextStream starts a response that is sent while it is being written.
func newTextStream(c echo.Context) flushWriter {
	c.Response().Header().Set(echo.HeaderContentType, "text/plain; charset=utf-8")
	c.Response().Header().Set("X-Accel-Buffering", "no") // nginx would hold back new lines
	return flushWriter{c.Response()}
}

// streamProgress sends one "percent<tab>status" line per step, and ends with "done" or "error<tab>message".
func streamProgress(c echo.Context, run func(services.Progress) error) error {
	w := newTextStream(c)

	// Writing fails once the page is closed, but the work itself goes on
	err := run(func(percent int, status string) { fmt.Fprintf(w, "%d\t%s\n", percent, status) })
	if err != nil {
		c.Logger().Error(err)
		fmt.Fprintf(w, "error\t%s\n", strings.ReplaceAll(err.Error(), "\n", " "))
		return nil
	}
	fmt.Fprintln(w, "done")
	return nil
}
