package natswire //nolint:testpackage // Pins the wire-visible span names the call sites share.

import "testing"

// This test fails if a span name changes shape: dashboards, saved searches, and
// the telemetry guide name these spans literally.
func TestRequestReplySpanNames(t *testing.T) {
	t.Parallel()
	cases := []struct {
		description string
		got         SpanName
		want        SpanName
	}{
		{"Adapter claim request", AdapterClaimRequestSpan, "adapter.claim.request"},
		{"Adapter heartbeat request", AdapterHeartbeatRequestSpan, "adapter.heartbeat.request"},
		{"Adapter release request", AdapterReleaseRequestSpan, "adapter.release.request"},
		{"Adapter registration request", AdapterRegistrationRequestSpan, "adapter.registration.request"},
		{"Adapter owned mappings request", AdapterOwnedMappingsRequestSpan, "adapter.owned_mappings.request"},
		{
			"Adapter Entity availability request",
			AdapterEntityAvailabilityRequestSpan,
			"adapter.entity_availability.request",
		},
		{
			"Adapter Entity enablement request",
			AdapterEntityEnablementRequestSpan,
			"adapter.entity_enablement.request",
		},
		{
			"Adapter notification registration request",
			AdapterNotificationRegistrationRequestSpan,
			"adapter.notification_registration.request",
		},
		{
			"Adapter function registration request",
			AdapterFunctionRegistrationRequestSpan,
			"adapter.function_registration.request",
		},
		{"Core Command request", CommandRequestSpan, "nats.command.request"},
		{"Core Function request", FunctionRequestSpan, "nats.function.request"},
		{"Core Notification request", NotificationRequestSpan, "nats.notification.request"},
		{"Core claim handle", ClaimHandleSpan, "nats.claim.handle"},
		{"Core heartbeat handle", HeartbeatHandleSpan, "nats.heartbeat.handle"},
		{"Core release handle", ReleaseHandleSpan, "nats.release.handle"},
		{"Core Device registration handle", DeviceRegistrationHandleSpan, "nats.registration.handle"},
		{"Core owned mappings handle", OwnedMappingsHandleSpan, "nats.owned_mappings.handle"},
		{"Core Entity availability handle", EntityAvailabilityHandleSpan, "nats.entity_availability.handle"},
		{"Core Entity enablement handle", EntityEnablementHandleSpan, "nats.entity_enablement.handle"},
		{
			"Core notification registration handle",
			NotificationRegistrationHandleSpan,
			"nats.notification_registration.handle",
		},
		{
			"Core function registration handle",
			FunctionRegistrationHandleSpan,
			"nats.function_registration.handle",
		},
	}
	for _, test := range cases {
		if test.got != test.want {
			t.Errorf("%s span name = %q, want %q", test.description, test.got, test.want)
		}
	}
}
