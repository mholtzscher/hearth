// Modified by Hearth; see HEARTH.md in the HAP source root.

package rtp_test

import (
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/rtp"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/tlv8"
)

func TestStreamController(t *testing.T) {
	t.Parallel()

	c := characteristic.NewSupportedVideoStreamConfiguration()
	c.Val = "AX8BAQACDAEBAQEBAgIBAAMBAAECgAcCAjgEAwEeAQIABQIC0AIDAR4BAoACAgJoAQMBHgEC4AECAg4BAwEeAQJAAQICtAADAR4BAgAFAgLAAwMBHgECAAQCAgADAwEeAQKAAgIC4AEDAR4BAuABAgJoAQMBHgECQAECAvAAAwEP"

	b := c.Value()
	if len(b) == 0 {
		t.Fatal("Zero length bytes")
	}

	var cfg rtp.VideoStreamConfiguration
	err := tlv8.Unmarshal(b, &cfg)
	if err != nil {
		t.Fatal(err)
	}
}

func TestMarshalVideoCodecConfiguration(t *testing.T) {
	t.Parallel()

	codec := rtp.NewH264VideoCodecConfiguration()
	b, err := tlv8.Marshal(codec)
	if err != nil {
		t.Fatal(err)
	}

	var c rtp.VideoCodecConfiguration
	err = tlv8.Unmarshal(b, &c)
	if err != nil {
		t.Fatal(err)
	}
}

func TestStreamingStatus(t *testing.T) {
	t.Parallel()

	c := characteristic.NewStreamingStatus()
	c.Val = "AQEA"

	b := c.Value()
	if len(b) == 0 {
		t.Fatalf("Zero length bytes")
	}

	var status rtp.StreamingStatus
	err := tlv8.Unmarshal(b, &status)
	if err != nil {
		t.Fatal(err)
	}
}
