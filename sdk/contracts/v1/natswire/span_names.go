package natswire

// SpanName is a fixed span name. Typing it keeps a display name such as a
// request kind from being passed where a span name belongs.
type SpanName string

// Span names for request/reply exchanges. Every request and server site passes
// one of these fixed constants, so a span name never derives from a display
// string or a subject. The Adapter constants name the Adapter waiting for Core.
// The Core constants name its requests to an Adapter and its serving of an
// Adapter's request.
const (
	AdapterClaimRequestSpan                    SpanName = "adapter.claim.request"
	AdapterHeartbeatRequestSpan                SpanName = "adapter.heartbeat.request"
	AdapterReleaseRequestSpan                  SpanName = "adapter.release.request"
	AdapterRegistrationRequestSpan             SpanName = "adapter.registration.request"
	AdapterOwnedMappingsRequestSpan            SpanName = "adapter.owned_mappings.request"
	AdapterEntityAvailabilityRequestSpan       SpanName = "adapter.entity_availability.request"
	AdapterEntityEnablementRequestSpan         SpanName = "adapter.entity_enablement.request"
	AdapterNotificationRegistrationRequestSpan SpanName = "adapter.notification_registration.request"
	AdapterFunctionRegistrationRequestSpan     SpanName = "adapter.function_registration.request"

	CommandRequestSpan                 SpanName = "nats.command.request"
	FunctionRequestSpan                SpanName = "nats.function.request"
	NotificationRequestSpan            SpanName = "nats.notification.request"
	ClaimHandleSpan                    SpanName = "nats.claim.handle"
	HeartbeatHandleSpan                SpanName = "nats.heartbeat.handle"
	ReleaseHandleSpan                  SpanName = "nats.release.handle"
	DeviceRegistrationHandleSpan       SpanName = "nats.registration.handle"
	OwnedMappingsHandleSpan            SpanName = "nats.owned_mappings.handle"
	EntityAvailabilityHandleSpan       SpanName = "nats.entity_availability.handle"
	EntityEnablementHandleSpan         SpanName = "nats.entity_enablement.handle"
	NotificationRegistrationHandleSpan SpanName = "nats.notification_registration.handle"
	FunctionRegistrationHandleSpan     SpanName = "nats.function_registration.handle"
)
