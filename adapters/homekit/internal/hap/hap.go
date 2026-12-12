// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

// Status codes for json communication.
const (
	JSONStatusSuccess                     = 0
	JSONStatusInsufficientPrivileges      = -70401
	JSONStatusServiceCommunicationFailure = -70402
	JSONStatusResourceBusy                = -70403
	JSONStatusReadOnlyCharacteristic      = -70404
	JSONStatusWriteOnlyCharacteristic     = -70405
	JSONStatusNotificationNotSupported    = -70406
	JSONStatusOutOfResource               = -70407
	JSONStatusOperationTimedOut           = -70408
	JSONStatusResourceDoesNotExist        = -70409
	JSONStatusInvalidValueInRequest       = -70410
)

// Error codes for TLV8 communication.
const (
	TlvErrorUnknown        = 0x1
	TlvErrorInvalidRequest = 0x2
	TlvErrorAuthentication = 0x2
	TlvErrorBackoff        = 0x3
	TlvErrorMaxPeers       = 0x4
	TlvErrorUnknownPeer    = 0x4
	TlvErrorMaxTries       = 0x5
	TlvErrorUnavailable    = 0x6
	TlvErrorBusy           = 0x7
)

const (
	// HTTPContentTypePairingTLV8 is the HTTP content type for TLV8 data.
	HTTPContentTypePairingTLV8 = "application/pairing+tlv8"

	// HTTPContentTypeHAPJSON is the HTTP content type for JSON data.
	HTTPContentTypeHAPJSON = "application/hap+json"
)

const (
	MethodPair          byte = 0x0 // pair
	MethodPairMFi       byte = 0x1 // MFi compliant accessory
	MethodVerifyPair    byte = 0x2 // verify a pairing
	MethodAddPairing    byte = 0x3 // add client through secure connection
	MethodDeletePairing byte = 0x4 // delete pairing through secure connection
	MethodListPairings  byte = 0x5
)

const (
	// PermissionUser is the user permission for a paired controller.
	PermissionUser byte = 0x0
	// PermissionAdmin is the administrator permission for a paired controller.
	PermissionAdmin byte = 0x1
)
