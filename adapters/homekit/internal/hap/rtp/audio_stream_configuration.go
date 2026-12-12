// Modified by Hearth; see HEARTH.md in the HAP source root.

package rtp

const (
	AudioCodecTypePCMU   = byte(0)
	AudioCodecTypePCMA   = 1
	AudioCodecTypeAACELD = 2
	AudioCodecTypeOpus   = 3
	AudioCodecTypeMSBC   = 4
	AudioCodecTypeAMR    = 5
	AudioCodecTypeARMWB  = 6

	AudioCodecBitrateVariable byte = 0
	AudioCodecBitrateConstant byte = 1

	AudioCodecSampleRate8Khz  byte = 0
	AudioCodecSampleRate16Khz byte = 1
	AudioCodecSampleRate24Khz byte = 2
)

type AudioStreamConfiguration struct {
	Codecs       []AudioCodecConfiguration `tlv8:"1"`
	ComfortNoise bool                      `tlv8:"2"`
}

type AudioCodecConfiguration struct {
	Type       byte                 `tlv8:"1"` // docu says 2 bytes?
	Parameters AudioCodecParameters `tlv8:"2"`
}

type AudioCodecParameters struct {
	Channels   byte `tlv8:"1"` // Default 1
	Bitrate    byte `tlv8:"2"`
	Samplerate byte `tlv8:"3"`

	// "Note: This TLV will only be presented in the Selected Audio"
	// PacketTime byte `tlv8:"4"` // RFC 4566, supported values: 20, 30, 40, 60 ms
}

func DefaultAudioStreamConfiguration() AudioStreamConfiguration {
	return AudioStreamConfiguration{
		Codecs: []AudioCodecConfiguration{
			NewOpusAudioCodecConfiguration(),
			NewAacEldAudioCodecConfiguration(),
		},
		ComfortNoise: false,
	}
}

func NewOpusAudioCodecConfiguration() AudioCodecConfiguration {
	return AudioCodecConfiguration{
		Type: AudioCodecTypeOpus,
		Parameters: AudioCodecParameters{
			Channels:   1,
			Bitrate:    AudioCodecBitrateVariable,
			Samplerate: AudioCodecSampleRate24Khz,
		},
	}
}

func NewAacEldAudioCodecConfiguration() AudioCodecConfiguration {
	return AudioCodecConfiguration{
		Type: AudioCodecTypeAACELD,
		Parameters: AudioCodecParameters{
			Channels:   1,
			Bitrate:    AudioCodecBitrateVariable,
			Samplerate: AudioCodecSampleRate16Khz,
		},
	}
}
