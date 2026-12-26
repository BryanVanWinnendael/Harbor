package handlers

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/BryanVanWinnendael/Harbor/views/container_views"
	"github.com/BryanVanWinnendael/Harbor/views/partials"
	"github.com/docker/docker/api/types"

	"github.com/labstack/echo/v4"
)

type ContainerService interface {
	GetContainers() ([]types.Container, error)
	GetContainer(id string) (types.ContainerJSON, error)
	RestartContainer(id string) error
	PauseContainer(id string) error
	UnpauseContainer(id string) error
	StreamContainerLogs(ctx context.Context, id string, period *dto.Period, w io.Writer) error
	DownloadContainerLogs(ctx context.Context, id string, period *dto.Period, w io.Writer) error
	AddRequests(ctx context.Context, id string, cause *dto.Cause) error
	StopContainer(id string) error
	StartContainer(id string) error
	RecreateContainer(id string) error
	RemoveContainer(id string) error
	ExecCommandInContainer(id, cmd string) (string, string, error)
	GetContainerStats(containerID string) (*dto.ContainerStats, error)
	PruneContainers() (string, error)
	PruneImages() (string, error)
	PruneVolumes() (string, error)
	PruneNetworks() (string, error)
	PruneAll() error
}

type HistoryService interface {
	GetHistory(container string, period *dto.Period) (*dto.UsageHistory, error)
	GetCause(container string, at time.Time) (*dto.Cause, error)
}

func NewContainerHandler(cs ContainerService, hs HistoryService) *ContainerHandler {
	return &ContainerHandler{
		ContainerServices: cs,
		HistoryServices:   hs,
	}
}

type ContainerHandler struct {
	ContainerServices ContainerService
	HistoryServices   HistoryService
}

func (cs *ContainerHandler) getContainers(c echo.Context) error {
	containers, err := cs.ContainerServices.GetContainers()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get containers"})
	}

	return renderView(c, container_views.ContainerRefresh(containers, nil))
}

func (cs *ContainerHandler) getPalette(c echo.Context) error {
	containers, err := cs.ContainerServices.GetContainers()
	if err != nil {
		c.Logger().Error(err) // the pages still work without Docker
	}

	return renderView(c, partials.PaletteItems(containers))
}

// bulkAction runs one action on every container in the "id" form values and returns the fresh list.
func (cs *ContainerHandler) bulkAction(c echo.Context) error {
	run, known := map[string]func(string) error{
		"start":   cs.ContainerServices.StartContainer,
		"stop":    cs.ContainerServices.StopContainer,
		"restart": cs.ContainerServices.RestartContainer,
		"unpause": cs.ContainerServices.UnpauseContainer,
	}[c.Param("action")]
	form, err := c.FormParams()
	if !known || err != nil || len(form["id"]) == 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Unknown action or no containers"})
	}

	errs := make([]error, len(form["id"]))
	var wg sync.WaitGroup
	for i, id := range form["id"] {
		wg.Go(func() { errs[i] = run(id) })
	}
	wg.Wait()

	var errMsgs []string
	for _, err := range errs {
		if err != nil {
			errMsgs = append(errMsgs, err.Error())
		}
	}

	containers, err := cs.ContainerServices.GetContainers()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get containers"})
	}

	return renderView(c, container_views.ContainerRefresh(containers, errMsgs))
}

func (cs *ContainerHandler) listContainers(c echo.Context) error {
	isError = false

	errMsgs := getFlashmessages(c, "error")

	containers, err := cs.ContainerServices.GetContainers()
	if err != nil {
		c.Logger().Error(err)
		errMsgs = append(errMsgs, "Can't reach Docker. Check that it is running and that Harbor may use /var/run/docker.sock")
	}

	return renderView(c, container_views.ContainerIndex(
		"Containers |",
		fromProtected,
		isError,
		errMsgs,
		getFlashmessages(c, "success"),
		container_views.ContainerHome(containers),
	))
}

// publishedURLs links every published port on the address this Harbor was opened with, keyed by port.
func publishedURLs(container types.ContainerJSON, harborHost string) map[string]string {
	host := (&url.URL{Host: harborHost}).Hostname()
	urls := map[string]string{}
	for _, bindings := range container.NetworkSettings.Ports {
		for _, binding := range bindings {
			urls[binding.HostPort] = "http://" + net.JoinHostPort(host, binding.HostPort)
		}
	}
	return urls
}

func (cs *ContainerHandler) getContainer(c echo.Context) error {
	id := c.Param("id")

	container, err := cs.ContainerServices.GetContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to get container")
		return c.Redirect(http.StatusSeeOther, "/")
	}

	// Links from the analytics page ask for the time around a spike
	var custom *dto.Period
	if c.QueryParam("range") == "custom" {
		custom, _ = getPeriod(c, time.Now())
	}

	return renderView(c, container_views.ContainerIndex(
		strings.TrimPrefix(container.Name, "/")+" |",
		fromProtected,
		isError,
		getFlashmessages(c, "error"),
		getFlashmessages(c, "success"),
		container_views.Container(container, publishedURLs(container, c.Request().Host), custom, c.QueryParam("at")),
	))
}

func (cs *ContainerHandler) getContainerStatus(c echo.Context) error {
	id := c.Param("id")

	container, err := cs.ContainerServices.GetContainer(id)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get container status"})
	}

	return renderView(c, container_views.ContainerStatus(container.State.Status))
}

// getContainerCause shows what may have caused a spike.
func (cs *ContainerHandler) getContainerCause(c echo.Context) error {
	at, err := strconv.ParseInt(c.QueryParam("at"), 10, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "Choose a time"})
	}
	container, err := cs.ContainerServices.GetContainer(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get container"})
	}
	cause, err := cs.HistoryServices.GetCause(strings.TrimPrefix(container.Name, "/"), time.Unix(at, 0))
	if err == nil {
		err = cs.ContainerServices.AddRequests(c.Request().Context(), container.ID, cause)
	}
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to find out what happened"})
	}
	return renderView(c, container_views.ContainerCause(cause))
}

// getPeriod is the time chosen above the graphs, or nil for live.
func getPeriod(c echo.Context, now time.Time) (*dto.Period, error) {
	switch c.QueryParam("range") {
	case "hour":
		return &dto.Period{From: now.Add(-time.Hour), To: now, Follow: true}, nil
	case "day":
		return &dto.Period{From: now.AddDate(0, 0, -1), To: now, Follow: true}, nil
	case "week":
		return &dto.Period{From: now.AddDate(0, 0, -7), To: now, Follow: true}, nil
	case "custom":
		from, fromErr := strconv.ParseInt(c.QueryParam("from"), 10, 64)
		to, toErr := strconv.ParseInt(c.QueryParam("to"), 10, 64)
		if fromErr != nil || toErr != nil || from >= to {
			return nil, errors.New("Choose a start that is before the end")
		}
		return &dto.Period{From: time.Unix(from, 0), To: time.Unix(to, 0), Follow: to > now.Unix()}, nil
	}
	return nil, nil
}

func (cs *ContainerHandler) getContainerLogs(c echo.Context) error {
	return cs.sendLogs(c, cs.ContainerServices.StreamContainerLogs)
}

func (cs *ContainerHandler) downloadContainerLogs(c echo.Context) error {
	container, err := cs.ContainerServices.GetContainer(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get container logs"})
	}

	name := strings.TrimPrefix(container.Name, "/") + ".log"
	c.Response().Header().Set(echo.HeaderContentDisposition, "attachment; filename="+name)
	return cs.sendLogs(c, cs.ContainerServices.DownloadContainerLogs)
}

func (cs *ContainerHandler) sendLogs(c echo.Context, send func(context.Context, string, *dto.Period, io.Writer) error) error {
	period, err := getPeriod(c, time.Now())
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	ctx := c.Request().Context()

	err = send(ctx, c.Param("id"), period, newTextStream(c))
	if err == nil || ctx.Err() != nil {
		return nil
	}
	if c.Response().Committed {
		c.Logger().Error(err)
		return nil
	}
	return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get container logs"})
}

func (cs *ContainerHandler) restartContainer(c echo.Context) error {
	id := c.Param("id")

	err := cs.ContainerServices.RestartContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to restart container")
		return c.Redirect(http.StatusSeeOther, "/containers/"+id)
	}

	setFlashmessages(c, "success", "Container restarted successfully")

	return c.Redirect(http.StatusSeeOther, "/containers/"+id)
}

func (cs *ContainerHandler) pauseContainer(c echo.Context) error {
	id := c.Param("id")

	err := cs.ContainerServices.PauseContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to pause container")
		return c.Redirect(http.StatusSeeOther, "/containers/"+id)
	}

	setFlashmessages(c, "success", "Container paused successfully")

	return c.Redirect(http.StatusSeeOther, "/containers/"+id)
}

func (cs *ContainerHandler) unpauseContainer(c echo.Context) error {
	id := c.Param("id")

	err := cs.ContainerServices.UnpauseContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to unpause container")
		return c.Redirect(http.StatusSeeOther, "/containers/"+id)
	}

	setFlashmessages(c, "success", "Container unpaused successfully")

	return c.Redirect(http.StatusSeeOther, "/containers/"+id)
}

func (cs *ContainerHandler) stopContainer(c echo.Context) error {
	id := c.Param("id")

	err := cs.ContainerServices.StopContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to stop container")
		return c.Redirect(http.StatusSeeOther, "/containers/"+id)
	}

	setFlashmessages(c, "success", "Container stopped successfully")

	return c.Redirect(http.StatusSeeOther, "/containers/"+id)
}

func (cs *ContainerHandler) startContainer(c echo.Context) error {
	id := c.Param("id")

	err := cs.ContainerServices.StartContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to start container")
		return c.Redirect(http.StatusSeeOther, "/containers/"+id)
	}

	setFlashmessages(c, "success", "Container started successfully")

	return c.Redirect(http.StatusSeeOther, "/containers/"+id)
}

func (cs *ContainerHandler) recreateContainer(c echo.Context) error {
	id := c.Param("id")

	err := cs.ContainerServices.RecreateContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to recreate container")
		return c.Redirect(http.StatusSeeOther, "/containers/"+id)
	}

	setFlashmessages(c, "success", "Container recreated successfully")

	return c.Redirect(http.StatusSeeOther, "/")
}

func (cs *ContainerHandler) removeContainer(c echo.Context) error {
	id := c.Param("id")

	err := cs.ContainerServices.RemoveContainer(id)
	if err != nil {
		setFlashmessages(c, "error", "Failed to remove container")
		return c.Redirect(http.StatusSeeOther, "/containers/"+id)
	}

	setFlashmessages(c, "success", "Container removed successfully")

	return c.Redirect(http.StatusSeeOther, "/")
}

func (cs *ContainerHandler) execCommandInContainer(c echo.Context) error {
	id := c.Param("id")
	cmd := c.FormValue("cmd")

	output, cwd, err := cs.ContainerServices.ExecCommandInContainer(id, cmd)
	if err != nil {
		setFlashmessages(c, "error", "Failed to run command in container")

		return c.JSON(
			http.StatusInternalServerError,
			map[string]string{
				"error": "Failed to run command in container",
			},
		)
	}

	return renderView(
		c,
		container_views.ContainerBashLine(cmd, output, cwd),
	)
}

func (cs *ContainerHandler) getContainerStats(c echo.Context) error {
	id := c.Param("id")

	stats, err := cs.ContainerServices.GetContainerStats(id)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get container stats"})
	}

	container, err := cs.ContainerServices.GetContainer(id)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get container stats"})
	}
	period, err := getPeriod(c, time.Now())
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	history, err := cs.HistoryServices.GetHistory(strings.TrimPrefix(container.Name, "/"), period)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get usage history"})
	}

	return renderView(c, container_views.ContainerStats(*stats, history))
}

func (cs *ContainerHandler) pruneContainers(c echo.Context) error {
	res, err := cs.ContainerServices.PruneContainers()
	if err != nil {
		setFlashmessages(c, "error", "Failed to prune containers")
		return c.Redirect(http.StatusSeeOther, "/")
	}

	setFlashmessages(c, "success", res)

	return c.Redirect(http.StatusSeeOther, "/")
}

func (cs *ContainerHandler) pruneImages(c echo.Context) error {
	res, err := cs.ContainerServices.PruneImages()
	if err != nil {
		setFlashmessages(c, "error", "Failed to prune images")
		return c.Redirect(http.StatusSeeOther, "/")
	}

	setFlashmessages(c, "success", res)

	return c.Redirect(http.StatusSeeOther, "/")
}

func (cs *ContainerHandler) pruneVolumes(c echo.Context) error {
	res, err := cs.ContainerServices.PruneVolumes()
	if err != nil {
		setFlashmessages(c, "error", "Failed to prune volumes")
		return c.Redirect(http.StatusSeeOther, "/")
	}

	setFlashmessages(c, "success", res)

	return c.Redirect(http.StatusSeeOther, "/")
}

func (cs *ContainerHandler) pruneNetworks(c echo.Context) error {
	_, err := cs.ContainerServices.PruneNetworks()
	if err != nil {
		setFlashmessages(c, "error", "Failed to prune networks")
		return c.Redirect(http.StatusSeeOther, "/")
	}

	setFlashmessages(c, "success", "Networks pruned successfully")

	return c.Redirect(http.StatusSeeOther, "/")
}

func (cs *ContainerHandler) pruneAll(c echo.Context) error {
	err := cs.ContainerServices.PruneAll()
	if err != nil {
		setFlashmessages(c, "error", "Failed to prune all")
		return c.Redirect(http.StatusSeeOther, "/")
	}

	setFlashmessages(c, "success", "All pruned successfully")

	return c.Redirect(http.StatusSeeOther, "/")
}
