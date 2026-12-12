// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeLockMechanism = "45"

type LockMechanism struct {
	*S

	LockCurrentState *characteristic.LockCurrentState
	LockTargetState  *characteristic.LockTargetState
}

func NewLockMechanism() *LockMechanism {
	s := LockMechanism{S: New(TypeLockMechanism)}

	s.LockCurrentState = characteristic.NewLockCurrentState()
	s.AddC(s.LockCurrentState.C)

	s.LockTargetState = characteristic.NewLockTargetState()
	s.AddC(s.LockTargetState.C)

	return &s
}
