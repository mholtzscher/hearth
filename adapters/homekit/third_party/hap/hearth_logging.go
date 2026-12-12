package hap

import (
	dnslog "github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/internal/dnssd/log"
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/log"
)

// DisableLogging suppresses HAP and DNS-SD package logs process-wide. Call it
// before NewServer to suppress logs emitted during setup as well as serving.
func DisableLogging() {
	log.Debug.Disable()
	log.Info.Disable()
	dnslog.Debug.Disable()
	dnslog.Info.Disable()
}
