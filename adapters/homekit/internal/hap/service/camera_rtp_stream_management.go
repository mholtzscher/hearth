// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeCameraRTPStreamManagement = "110"

type CameraRTPStreamManagement struct {
	*S

	SupportedVideoStreamConfiguration *characteristic.SupportedVideoStreamConfiguration
	SupportedAudioStreamConfiguration *characteristic.SupportedAudioStreamConfiguration
	SupportedRTPConfiguration         *characteristic.SupportedRTPConfiguration
	SelectedRTPStreamConfiguration    *characteristic.SelectedRTPStreamConfiguration
	StreamingStatus                   *characteristic.StreamingStatus
	SetupEndpoints                    *characteristic.SetupEndpoints
}

func NewCameraRTPStreamManagement() *CameraRTPStreamManagement {
	s := CameraRTPStreamManagement{
		S:                                 New(TypeCameraRTPStreamManagement),
		SupportedVideoStreamConfiguration: characteristic.NewSupportedVideoStreamConfiguration(),
		SupportedAudioStreamConfiguration: characteristic.NewSupportedAudioStreamConfiguration(),
		SupportedRTPConfiguration:         characteristic.NewSupportedRTPConfiguration(),
		SelectedRTPStreamConfiguration:    characteristic.NewSelectedRTPStreamConfiguration(),
		StreamingStatus:                   characteristic.NewStreamingStatus(),
		SetupEndpoints:                    characteristic.NewSetupEndpoints(),
	}
	s.Cs = append(s.Cs,
		s.SupportedVideoStreamConfiguration.C,
		s.SupportedAudioStreamConfiguration.C,
		s.SupportedRTPConfiguration.C,
		s.SelectedRTPStreamConfiguration.C,
		s.StreamingStatus.C,
		s.SetupEndpoints.C,
	)

	return &s
}
