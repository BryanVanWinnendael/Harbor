package handlers

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/BryanVanWinnendael/Harbor/services"
	"github.com/BryanVanWinnendael/Harbor/views/container_views"
	"github.com/docker/docker/api/types"

	"github.com/labstack/echo/v4"
)

type ContainerService interface {
	GetContainers() ([]types.Container, error)
	GetContainer(id string) (types.ContainerJSON, error)
	RestartContainer(id string) error
	PauseContainer(id string) error
	UnpauseContainer(id string) error
	StreamContainerLogs(ctx context.Context, id string, follow bool, w io.Writer) error
	StopContainer(id string) error
	StartContainer(id string) error
	RecreateContainer(id string) error
	RemoveContainer(id string) error
	SetupMySQLContainer(containerName, rootPassword, databaseName, hostPort string, public bool, progress services.Progress) error
	ExecCommandInContainer(id, cmd string) (string, string, error)
	GetContainerStats(containerID string) (*dto.ContainerStats, error)
	PruneContainers() (string, error)
	PruneImages() (string, error)
	PruneVolumes() (string, error)
	PruneNetworks() (string, error)
	PruneAll() error
}

type HistoryService interface {
	GetHistory(container, period string, now time.Time) (*dto.UsageHistory, error)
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

	return renderView(c, container_views.ContainerIndex(
		strings.TrimPrefix(container.Name, "/")+" |",
		fromProtected,
		isError,
		getFlashmessages(c, "error"),
		getFlashmessages(c, "success"),
		container_views.Container(container, publishedURLs(container, c.Request().Host)),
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

func (cs *ContainerHandler) getContainerLogs(c echo.Context) error {
	return cs.sendLogs(c, true)
}

func (cs *ContainerHandler) downloadContainerLogs(c echo.Context) error {
	container, err := cs.ContainerServices.GetContainer(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get container logs"})
	}

	name := strings.TrimPrefix(container.Name, "/") + ".log"
	c.Response().Header().Set(echo.HeaderContentDisposition, "attachment; filename="+name)
	return cs.sendLogs(c, false)
}

func (cs *ContainerHandler) sendLogs(c echo.Context, follow bool) error {
	ctx := c.Request().Context()

	err := cs.ContainerServices.StreamContainerLogs(ctx, c.Param("id"), follow, newTextStream(c))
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

func (cs *ContainerHandler) setupMySQLContainer(c echo.Context) error {
	containerName := c.FormValue("containerName")
	rootPassword := c.FormValue("rootPassword")
	databaseName := c.FormValue("databaseName")
	hostPort := c.FormValue("hostPort")

	return streamProgress(c, func(progress services.Progress) error {
		return cs.ContainerServices.SetupMySQLContainer(containerName, rootPassword, databaseName, hostPort, c.FormValue("public") != "", progress)
	})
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
	history, err := cs.HistoryServices.GetHistory(strings.TrimPrefix(container.Name, "/"), c.QueryParam("range"), time.Now())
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
