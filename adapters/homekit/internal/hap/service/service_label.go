// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeServiceLabel = "CC"

type Label struct {
	*S

	ServiceLabelNamespace *characteristic.ServiceLabelNamespace
}

func NewServiceLabel() *Label {
	s := Label{S: New(TypeServiceLabel)}

	s.ServiceLabelNamespace = characteristic.NewServiceLabelNamespace()
	s.AddC(s.ServiceLabelNamespace.C)

	return &s
}
