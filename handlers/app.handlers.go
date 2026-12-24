package handlers

import (
	"strings"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/BryanVanWinnendael/Harbor/services"
	"github.com/labstack/echo/v4"
)

type AppService interface {
	CreateApp(app dto.NewApp, progress services.Progress) error
}

func NewAppHandler(as AppService) *AppHandler {
	return &AppHandler{
		AppServices: as,
	}
}

type AppHandler struct {
	AppServices AppService
}

func (ah *AppHandler) createApp(c echo.Context) error {
	app := dto.NewApp{
		Kind:     c.FormValue("kind"),
		Name:     strings.TrimSpace(c.FormValue("name")),
		Password: c.FormValue("password"),
		Database: c.FormValue("database"),
		Port:     c.FormValue("port"),
		Public:   c.FormValue("public") != "",
	}
	return streamProgress(c, func(progress services.Progress) error {
		return ah.AppServices.CreateApp(app, progress)
	})
}
