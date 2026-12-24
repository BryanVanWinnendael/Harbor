package handlers

import (
	"net/http"

	"github.com/BryanVanWinnendael/Harbor/dto"
	"github.com/BryanVanWinnendael/Harbor/views/storage_views"
	"github.com/labstack/echo/v4"
)

type StorageService interface {
	GetVolumes() ([]dto.Volume, error)
	GetNetworks() ([]dto.Network, error)
	RemoveVolume(name string) error
	RemoveNetwork(id string) error
}

func NewStorageHandler(ss StorageService) *StorageHandler {
	return &StorageHandler{
		StorageServices: ss,
	}
}

type StorageHandler struct {
	StorageServices StorageService
}

func (sh *StorageHandler) getStoragePage(c echo.Context) error {
	return renderView(c, storage_views.StorageIndex(
		"Volumes & networks |",
		fromProtected,
		isError,
		getFlashmessages(c, "error"),
		getFlashmessages(c, "success"),
		storage_views.StorageHome(),
	))
}

func (sh *StorageHandler) getVolumes(c echo.Context) error {
	volumes, err := sh.StorageServices.GetVolumes()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get volumes"})
	}
	return renderView(c, storage_views.Volumes(volumes))
}

func (sh *StorageHandler) getNetworks(c echo.Context) error {
	networks, err := sh.StorageServices.GetNetworks()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "Failed to get networks"})
	}
	return renderView(c, storage_views.Networks(networks))
}

func (sh *StorageHandler) removeVolume(c echo.Context) error {
	return sh.removed(c, "Volume", sh.StorageServices.RemoveVolume(c.Param("name")))
}

func (sh *StorageHandler) removeNetwork(c echo.Context) error {
	return sh.removed(c, "Network", sh.StorageServices.RemoveNetwork(c.Param("id")))
}

func (sh *StorageHandler) removed(c echo.Context, kind string, err error) error {
	if err != nil {
		setFlashmessages(c, "error", err.Error())
	} else {
		setFlashmessages(c, "success", kind+" removed")
	}
	return c.Redirect(http.StatusSeeOther, "/storage")
}
