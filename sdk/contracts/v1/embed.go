package v1

import "embed"

const (
	AdapterFunctionRegistrationRequestSchemaID  = "urn:hearth:schema:adapter-function-registration-request:v1"
	AdapterFunctionRegistrationResponseSchemaID = "urn:hearth:schema:adapter-function-registration-response:v1"
	AdapterFunctionInvokeRequestSchemaID        = "urn:hearth:schema:adapter-function-invoke-request:v1"
	AdapterFunctionInvokeResponseSchemaID       = "urn:hearth:schema:adapter-function-invoke-response:v1"
	AdapterHealthUpdateSchemaID                 = "urn:hearth:schema:adapter-health-update:v1"
	CommonSchemaID                              = "urn:hearth:schema:common:v1"
	NotificationRegistrationRequestSchemaID     = "urn:hearth:schema:notification-registration-request:v1"
	NotificationRegistrationResponseSchemaID    = "urn:hearth:schema:notification-registration-response:v1"
	NotificationSendRequestSchemaID             = "urn:hearth:schema:notification-send-request:v1"
	NotificationSendResponseSchemaID            = "urn:hearth:schema:notification-send-response:v1"
	AdapterClaimRequestSchemaID                 = "urn:hearth:schema:adapter-claim-request:v1"
	AdapterClaimResponseSchemaID                = "urn:hearth:schema:adapter-claim-response:v1"
	AdapterHeartbeatRequestSchemaID             = "urn:hearth:schema:adapter-heartbeat-request:v1"
	AdapterHeartbeatResponseSchemaID            = "urn:hearth:schema:adapter-heartbeat-response:v1"
	AdapterReleaseRequestSchemaID               = "urn:hearth:schema:adapter-release-request:v1"
	AdapterReleaseResponseSchemaID              = "urn:hearth:schema:adapter-release-response:v1"
	EntityAvailabilityRequestSchemaID           = "urn:hearth:schema:entity-availability-request:v1"
	EntityAvailabilityResponseSchemaID          = "urn:hearth:schema:entity-availability-response:v1"
	RegistrationRequestSchemaID                 = "urn:hearth:schema:registration-request:v1"
	RegistrationResponseSchemaID                = "urn:hearth:schema:registration-response:v1"
	ObservationSchemaID                         = "urn:hearth:schema:observation:v1"
	EntityEventSchemaID                         = "urn:hearth:schema:entity-event:v1"
	ObservationFactSchemaID                     = "urn:hearth:schema:observation-fact:v1"
	EntityEventFactSchemaID                     = "urn:hearth:schema:entity-event-fact:v1"
	AvailabilityFactSchemaID                    = "urn:hearth:schema:availability-fact:v1"
	CommandRequestSchemaID                      = "urn:hearth:schema:command-request:v1"
	CommandResponseSchemaID                     = "urn:hearth:schema:command-response:v1"
	EntityEnablementRequestSchemaID             = "urn:hearth:schema:entity-enablement-request:v1"
	EntityEnablementResponseSchemaID            = "urn:hearth:schema:entity-enablement-response:v1"
	OwnedMappingsRequestSchemaID                = "urn:hearth:schema:owned-mappings-request:v1"
	OwnedMappingsResponseSchemaID               = "urn:hearth:schema:owned-mappings-response:v1"
)

// FS contains the authoritative Hearth v1 JSON Schemas.
//
//go:embed *.schema.json
var FS embed.FS

func SchemaFiles() map[string]string {
	return map[string]string{
		AdapterFunctionRegistrationRequestSchemaID:  "adapter-function-registration-request.schema.json",
		AdapterFunctionRegistrationResponseSchemaID: "adapter-function-registration-response.schema.json",
		AdapterFunctionInvokeRequestSchemaID:        "adapter-function-invoke-request.schema.json",
		AdapterFunctionInvokeResponseSchemaID:       "adapter-function-invoke-response.schema.json",
		AdapterHealthUpdateSchemaID:                 "adapter-health-update.schema.json",
		NotificationRegistrationRequestSchemaID:     "notification-registration-request.schema.json",
		NotificationRegistrationResponseSchemaID:    "notification-registration-response.schema.json",
		NotificationSendRequestSchemaID:             "notification-send-request.schema.json",
		NotificationSendResponseSchemaID:            "notification-send-response.schema.json",
		CommonSchemaID:                              "common.schema.json",
		AdapterClaimRequestSchemaID:                 "adapter-claim-request.schema.json",
		AdapterClaimResponseSchemaID:                "adapter-claim-response.schema.json",
		AdapterHeartbeatRequestSchemaID:             "adapter-heartbeat-request.schema.json",
		AdapterHeartbeatResponseSchemaID:            "adapter-heartbeat-response.schema.json",
		AdapterReleaseRequestSchemaID:               "adapter-release-request.schema.json",
		AdapterReleaseResponseSchemaID:              "adapter-release-response.schema.json",
		EntityAvailabilityRequestSchemaID:           "entity-availability-request.schema.json",
		EntityAvailabilityResponseSchemaID:          "entity-availability-response.schema.json",
		RegistrationRequestSchemaID:                 "registration-request.schema.json",
		RegistrationResponseSchemaID:                "registration-response.schema.json",
		ObservationSchemaID:                         "observation.schema.json",
		EntityEventSchemaID:                         "entity-event.schema.json",
		ObservationFactSchemaID:                     "observation-fact.schema.json",
		EntityEventFactSchemaID:                     "entity-event-fact.schema.json",
		AvailabilityFactSchemaID:                    "availability-fact.schema.json",
		CommandRequestSchemaID:                      "command-request.schema.json",
		CommandResponseSchemaID:                     "command-response.schema.json",
		EntityEnablementRequestSchemaID:             "entity-enablement-request.schema.json",
		EntityEnablementResponseSchemaID:            "entity-enablement-response.schema.json",
		OwnedMappingsRequestSchemaID:                "owned-mappings-request.schema.json",
		OwnedMappingsResponseSchemaID:               "owned-mappings-response.schema.json",
	}
}
