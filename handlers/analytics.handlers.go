package handlers

import (
	"time"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/BryanVanWinnendael/Harbor/views/analytics_views"
	"github.com/labstack/echo/v4"
)

type AnalyticsService interface {
	GetTotalUsage() (dto.UsageDTO, error)
	GetContainersCpuUsage() (dto.ContainersCpuUsageDTO, error)
	GetContainersMemoryUsage() (dto.ContainersMemoryUsageDTO, error)
	GetContainersNetworkUsage() (dto.ContainersNetworkUsageDTO, error)
	GetContainersDiskUsage() (dto.ContainersDiskUsageDTO, error)
	GetTotalHistory(period dto.Period) (*dto.UsageHistory, error)
	GetSpikes(period dto.Period) ([]dto.Spike, error)
}

func NewAnalyticsHandler(as AnalyticsService) *AnalyticsHandler {
	return &AnalyticsHandler{
		AnalyticsServices: as,
	}
}

type AnalyticsHandler struct {
	AnalyticsServices AnalyticsService
}

func (is *AnalyticsHandler) getAnalyticsPage(c echo.Context) error {
	return renderView(c, analytics_views.AnalyticsIndex(
		"Analytics |",
		fromProtected,
		isError,
		getFlashmessages(c, "error"),
		getFlashmessages(c, "success"),
		analytics_views.AnalyticsHome(),
	))
}

func (is *AnalyticsHandler) getHistory(c echo.Context) error {
	period, err := getPeriod(c, time.Now())
	if err != nil || period == nil {
		return c.JSON(400, map[string]string{"error": "Choose a period"})
	}

	history, err := is.AnalyticsServices.GetTotalHistory(*period)
	if err != nil {
		return c.JSON(500, map[string]string{
			"error": err.Error(),
		})
	}
	spikes, err := is.AnalyticsServices.GetSpikes(*period)
	if err != nil {
		return c.JSON(500, map[string]string{
			"error": err.Error(),
		})
	}

	return renderView(c, analytics_views.AnalyticsHistory(history, spikes))
}

func (is *AnalyticsHandler) getUsage(c echo.Context) error {
	usage, err := is.AnalyticsServices.GetTotalUsage()
	if err != nil {
		return c.JSON(500, map[string]string{
			"error": err.Error(),
		})
	}

	return renderView(c, analytics_views.AnalyticsUsage(usage, false))
}

func (is *AnalyticsHandler) getContainersCpuUsage(c echo.Context) error {
	usage, err := is.AnalyticsServices.GetContainersCpuUsage()
	if err != nil {
		return c.JSON(500, map[string]string{
			"error": err.Error(),
		})
	}

	return renderView(c, analytics_views.AnalyticsCpuUsage(usage, false))
}

func (is *AnalyticsHandler) getContainersMemoryUsage(c echo.Context) error {
	usage, err := is.AnalyticsServices.GetContainersMemoryUsage()
	if err != nil {
		return c.JSON(500, map[string]string{
			"error": err.Error(),
		})
	}

	return renderView(c, analytics_views.AnalyticsMemoryUsage(usage, false))
}

func (is *AnalyticsHandler) getContainersNetworkUsage(c echo.Context) error {
	usage, err := is.AnalyticsServices.GetContainersNetworkUsage()
	if err != nil {
		return c.JSON(500, map[string]string{
			"error": err.Error(),
		})
	}

	return renderView(c, analytics_views.AnalyticsNetworkUsage(usage, false))
}

func (is *AnalyticsHandler) getContainersDiskUsage(c echo.Context) error {
	usage, err := is.AnalyticsServices.GetContainersDiskUsage()
	if err != nil {
		return c.JSON(500, map[string]string{
			"error": err.Error(),
		})
	}

	return renderView(c, analytics_views.AnalyticsDiskUsage(usage, false))
}
