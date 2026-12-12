// Modified by Hearth; see HEARTH.md in the HAP source root.

package rtp

type Configuration struct {
	Suites []SupportedCryptoSuite `tlv8:"-"`
}

func NewConfiguration(suite byte) Configuration {
	return Configuration{[]SupportedCryptoSuite{
		SupportedCryptoSuite{suite},
	}}
}

type SupportedCryptoSuite struct {
	Type byte `tlv8:"2"`
}

const (
	CryptoSuiteAESCM128HMACSHA1_80 = byte(0)
	CryptoSuiteAES256CMHMACSHA1_80 = 1
	CryptoSuiteNone                = 2
)
