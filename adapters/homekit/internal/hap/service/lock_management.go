// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeLockManagement = "44"

type LockManagement struct {
	*S

	LockControlPoint *characteristic.LockControlPoint
	Version          *characteristic.Version
}

func NewLockManagement() *LockManagement {
	s := LockManagement{S: New(TypeLockManagement)}

	s.LockControlPoint = characteristic.NewLockControlPoint()
	s.AddC(s.LockControlPoint.C)

	s.Version = characteristic.NewVersion()
	s.AddC(s.Version.C)

	return &s
}
