package hearthd

import (
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/household"
)

func newDevicesPresenter(settings household.Settings) *devices.Presenter {
	return devices.NewPresenter(settings.UnitSystem, devices.TableConverter{})
}
