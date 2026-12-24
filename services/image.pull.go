package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/docker/go-units"
)

// Progress is told how far something is, from 0 to 100, every time that changes.
type Progress = func(percent int, status string)

// pullImage waits for the download: Docker reports progress, and late errors, in the response body
func pullImage(cli *client.Client, name string, progress Progress) error {
	body, err := cli.ImagePull(context.Background(), name, image.PullOptions{})
	if err != nil {
		return err
	}
	defer body.Close()

	return readPull(body, progress)
}

func readPull(body io.Reader, progress Progress) error {
	type layer struct{ current, total int64 }
	layers := map[string]layer{}
	percent, status := 0, ""

	for dec := json.NewDecoder(body); ; {
		var event struct {
			ID, Status, Error string
			ProgressDetail    struct{ Current, Total int64 }
		}
		if err := dec.Decode(&event); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if event.Error != "" {
			return errors.New(event.Error)
		}

		switch event.Status {
		case "Downloading":
			layers[event.ID] = layer{event.ProgressDetail.Current, event.ProgressDetail.Total}
		case "Download complete", "Pull complete":
			layers[event.ID] = layer{layers[event.ID].total, layers[event.ID].total}
		default:
			continue
		}

		var sum layer
		for _, l := range layers {
			sum.current += l.current
			sum.total += l.total
		}
		if sum.total <= 0 {
			continue
		}

		// Docker finds more layers along the way, which must not move the bar back
		newPercent := max(percent, int(sum.current*100/sum.total))
		newStatus := "Unpacking…"
		if sum.current < sum.total {
			newStatus = fmt.Sprintf("Downloading %s of %s", units.HumanSize(float64(sum.current)), units.HumanSize(float64(sum.total)))
		}
		if newPercent != percent || newStatus != status {
			percent, status = newPercent, newStatus
			progress(percent, status)
		}
	}
}
