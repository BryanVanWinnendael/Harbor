package handlers

import (
	"net/http"
	"strings"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/BryanVanWinnendael/Harbor/views/alert_views"
	"github.com/labstack/echo/v4"
)

type AlertService interface {
	GetSettings() (dto.AlertSettings, error)
	SaveSettings(settings dto.AlertSettings) error
	SendTest() error
}

func NewAlertHandler(as AlertService) *AlertHandler {
	return &AlertHandler{
		AlertServices: as,
	}
}

type AlertHandler struct {
	AlertServices AlertService
}

func (ah *AlertHandler) getAlerts(c echo.Context) error {
	settings, err := ah.AlertServices.GetSettings()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get alert settings"})
	}

	return renderView(c, alert_views.AlertIndex(
		"Alerts |",
		fromProtected,
		isError,
		getFlashmessages(c, "error"),
		getFlashmessages(c, "success"),
		alert_views.AlertHome(settings),
	))
}

func (ah *AlertHandler) saveAlerts(c echo.Context) error {
	err := ah.AlertServices.SaveSettings(dto.AlertSettings{
		Enabled:   c.FormValue("enabled") != "",
		Spikes:    c.FormValue("spikes") != "",
		Recipient: strings.TrimSpace(c.FormValue("recipient")),
		Host:      strings.TrimSpace(c.FormValue("host")),
		Port:      strings.TrimSpace(c.FormValue("port")),
		Username:  strings.TrimSpace(c.FormValue("username")),
		Password:  c.FormValue("password"),
	})
	message := "Alert settings saved"
	if err == nil && c.FormValue("test") != "" {
		err = ah.AlertServices.SendTest()
		message = "Saved, and the test email is on its way"
	}

	if err != nil {
		setFlashmessages(c, "error", "Alerts: "+err.Error())
	} else {
		setFlashmessages(c, "success", message)
	}
	return c.Redirect(http.StatusSeeOther, "/alerts")
}
