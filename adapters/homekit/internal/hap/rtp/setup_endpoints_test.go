// Modified by Hearth; see HEARTH.md in the HAP source root.

package rtp_test

import (
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/rtp"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/tlv8"
)

func TestSetupEndpoints(t *testing.T) {
	t.Parallel()

	c := characteristic.NewSetupEndpoints()
	c.Val = "ARBz21VuCupGZre3A62biD8XAxkBAQACDDE5Mi4xNjguMC4xMwMC+OUEAurRBCUCEPpLBUWQEzkfFiGd1qkieqoDDi8cIMO0Vl1+kegzGgnpAQEABSUCEJQ27Ze9EEmuxcIVPhDEs68DDlaHwww6f6d5+NSClT7TAQEA"

	b := c.Value()

	var setup rtp.SetupEndpoints
	err := tlv8.Unmarshal(b, &setup)
	if err != nil {
		t.Fatal(err)
	}
}
