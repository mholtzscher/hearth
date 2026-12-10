package httpapi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// AdmissionCauseBody is one explicit public provenance variant.
type AdmissionCauseBody struct{ Variant AdmissionCauseVariant }

// AdmissionCauseVariant is a concrete public provenance DTO.
//
//sumtype:decl
type AdmissionCauseVariant interface{ isAdmissionCauseBody() }

type ManualCauseBody struct {
	Kind string `json:"kind" enum:"manual"`
}
type ScheduleCauseBody struct {
	Kind string `json:"kind" enum:"schedule"`
}
type InvocationCauseBody struct {
	Kind               string `json:"kind"                 enum:"invocation"`
	ParentAutomationID string `json:"parent_automation_id"`
	ParentRunID        string `json:"parent_run_id"`
	ParentStepID       string `json:"parent_step_id"`
}
type DeviceFactCauseBody struct {
	Kind string         `json:"kind" enum:"device_fact"`
	Fact DeviceFactBody `json:"fact"`
}
type HeldStateCauseBody struct {
	Kind     string                `json:"kind"     enum:"held_state"`
	Evidence HeldStateEvidenceBody `json:"evidence"`
}
type HeldBaselineCauseBody struct {
	Kind     string                   `json:"kind"     enum:"held_baseline"`
	Evidence HeldBaselineEvidenceBody `json:"evidence"`
}
type HeldAvailabilityCauseBody struct {
	Kind     string                       `json:"kind"     enum:"held_availability"`
	Evidence HeldAvailabilityEvidenceBody `json:"evidence"`
}

func (ManualCauseBody) isAdmissionCauseBody()           {}
func (ScheduleCauseBody) isAdmissionCauseBody()         {}
func (InvocationCauseBody) isAdmissionCauseBody()       {}
func (DeviceFactCauseBody) isAdmissionCauseBody()       {}
func (HeldStateCauseBody) isAdmissionCauseBody()        {}
func (HeldBaselineCauseBody) isAdmissionCauseBody()     {}
func (HeldAvailabilityCauseBody) isAdmissionCauseBody() {}

// DeviceFactBody retains the family-specific identity and complete evidence.
type DeviceFactBody struct{ Variant DeviceFactVariant }

// DeviceFactVariant is a concrete public Fact DTO.
//
//sumtype:decl
type DeviceFactVariant interface{ isDeviceFactBody() }

type ObservationFactBody struct {
	FactID        string          `json:"fact_id"`
	Family        string          `json:"family"                   enum:"observation"`
	EntityID      string          `json:"entity_id"`
	EmittedAt     time.Time       `json:"emitted_at"`
	ObservationID string          `json:"observation_id"`
	Disposition   string          `json:"disposition"`
	Value         json.RawMessage `json:"value"`
	PreviousValue json.RawMessage `json:"previous_value,omitempty"`
}
type EntityEventFactBody struct {
	FactID    string    `json:"fact_id"`
	Family    string    `json:"family"     enum:"entity_event"`
	EntityID  string    `json:"entity_id"`
	EmittedAt time.Time `json:"emitted_at"`
	EventID   string    `json:"event_id"`
	Name      string    `json:"name"`
}

func (ObservationFactBody) isDeviceFactBody() {}
func (EntityEventFactBody) isDeviceFactBody() {}

func admissionCauseBody(cause automations.AdmissionCause) AdmissionCauseBody {
	switch cause := cause.(type) {
	case automations.ManualCause:
		return AdmissionCauseBody{Variant: ManualCauseBody{Kind: "manual"}}
	case automations.ScheduleCause:
		return AdmissionCauseBody{Variant: ScheduleCauseBody{Kind: "schedule"}}
	case automations.InvocationCause:
		return AdmissionCauseBody{Variant: InvocationCauseBody{
			Kind: "invocation", ParentAutomationID: string(cause.ParentAutomationID),
			ParentRunID: string(cause.ParentRunID), ParentStepID: string(cause.ParentStepID),
		}}
	case automations.DeviceFactCause:
		return AdmissionCauseBody{Variant: DeviceFactCauseBody{Kind: "device_fact", Fact: deviceFactBody(cause.Fact)}}
	case automations.HeldStateCause:
		return AdmissionCauseBody{
			Variant: HeldStateCauseBody{Kind: "held_state", Evidence: heldStateEvidenceBody(cause.Evidence)},
		}
	case automations.HeldBaselineCause:
		return AdmissionCauseBody{
			Variant: HeldBaselineCauseBody{
				Kind: "held_baseline", Evidence: heldBaselineEvidenceBody(cause.Evidence),
			},
		}
	case automations.HeldAvailabilityCause:
		return AdmissionCauseBody{
			Variant: HeldAvailabilityCauseBody{
				Kind: "held_availability", Evidence: heldAvailabilityEvidenceBody(cause.Evidence),
			},
		}
	default:
		panic("invalid retained admission cause")
	}
}

func deviceFactBody(fact automations.DeviceFact) DeviceFactBody {
	switch fact := fact.(type) {
	case automations.ObservationFact:
		return DeviceFactBody{Variant: ObservationFactBody{
			FactID: string(
				fact.FactID,
			),
			Family:        "observation",
			EntityID:      string(fact.EntityID),
			EmittedAt:     fact.EmittedAt,
			ObservationID: string(fact.ObservationID),
			Disposition:   string(fact.Disposition),
			Value: append(
				json.RawMessage(nil),
				fact.Value...),
			PreviousValue: append(json.RawMessage(nil), fact.PreviousValue...),
		}}
	case automations.AvailabilityFact:
		panic("availability facts are not immediate admission causes")
	case automations.EntityEventFact:
		return DeviceFactBody{Variant: EntityEventFactBody{
			FactID: string(
				fact.FactID,
			),
			Family:    "entity_event",
			EntityID:  string(fact.EntityID),
			EmittedAt: fact.EmittedAt,
			EventID:   string(fact.EventID),
			Name:      string(fact.Name),
		}}
	default:
		panic("invalid retained Device Fact")
	}
}

func (AdmissionCauseBody) Schema(registry huma.Registry) *huma.Schema {
	return &huma.Schema{OneOf: []*huma.Schema{
		registry.Schema(reflect.TypeFor[ManualCauseBody](), true, ""),
		registry.Schema(reflect.TypeFor[ScheduleCauseBody](), true, ""),
		registry.Schema(reflect.TypeFor[InvocationCauseBody](), true, ""),
		registry.Schema(reflect.TypeFor[DeviceFactCauseBody](), true, ""),
		registry.Schema(reflect.TypeFor[HeldStateCauseBody](), true, ""),
		registry.Schema(reflect.TypeFor[HeldBaselineCauseBody](), true, ""),
		registry.Schema(reflect.TypeFor[HeldAvailabilityCauseBody](), true, ""),
	}}
}

func (DeviceFactBody) Schema(registry huma.Registry) *huma.Schema {
	return &huma.Schema{OneOf: []*huma.Schema{
		registry.Schema(reflect.TypeFor[ObservationFactBody](), true, ""),
		registry.Schema(reflect.TypeFor[EntityEventFactBody](), true, ""),
	}}
}

func (body AdmissionCauseBody) MarshalJSON() ([]byte, error) {
	switch body.Variant.(type) {
	case ManualCauseBody, ScheduleCauseBody, InvocationCauseBody, DeviceFactCauseBody,
		HeldStateCauseBody, HeldBaselineCauseBody, HeldAvailabilityCauseBody:
		return json.Marshal(body.Variant)
	default:
		return nil, fmt.Errorf("invalid Cause DTO %T", body.Variant)
	}
}

func (body DeviceFactBody) MarshalJSON() ([]byte, error) {
	switch body.Variant.(type) {
	case ObservationFactBody, EntityEventFactBody:
		return json.Marshal(body.Variant)
	default:
		return nil, fmt.Errorf("invalid Fact DTO %T", body.Variant)
	}
}

// HeldStateEvidenceBody records the Trigger and scheduled hold window.
type HeldStateEvidenceBody struct {
	TriggerID string    `json:"trigger_id"`
	StartedAt time.Time `json:"started_at"`
	DueAt     time.Time `json:"due_at"`
}

func heldStateEvidenceBody(evidence automations.HeldStateEvidence) HeldStateEvidenceBody {
	return HeldStateEvidenceBody{
		TriggerID: string(evidence.TriggerID), StartedAt: evidence.StartedAt, DueAt: evidence.DueAt,
	}
}

// HeldBaselineEvidenceBody records the hold window and the reading and Baseline
// the Trigger compared at expiry. Values are canonical units.
type HeldBaselineEvidenceBody struct {
	TriggerID string               `json:"trigger_id"`
	StartedAt time.Time            `json:"started_at"`
	DueAt     time.Time            `json:"due_at"`
	Value     float64              `json:"value"`
	Threshold float64              `json:"threshold"`
	Baseline  BaselineEvidenceBody `json:"baseline"`
}

// BaselineEvidenceBody records the usual level and spread one hour used.
type BaselineEvidenceBody struct {
	HourStart time.Time `json:"hour_start"`
	Center    float64   `json:"center"`
	Spread    float64   `json:"spread"`
	Samples   int       `json:"samples"`
	From      time.Time `json:"from"`
}

// HeldAvailabilityEvidenceBody records the hold window and the effective status
// read at expiry.
type HeldAvailabilityEvidenceBody struct {
	TriggerID  string    `json:"trigger_id"`
	StartedAt  time.Time `json:"started_at"`
	DueAt      time.Time `json:"due_at"`
	Status     string    `json:"status"`
	ReasonCode string    `json:"reason_code"`
}

func heldAvailabilityEvidenceBody(
	evidence automations.HeldAvailabilityEvidence,
) HeldAvailabilityEvidenceBody {
	return HeldAvailabilityEvidenceBody{
		TriggerID: string(evidence.TriggerID), StartedAt: evidence.StartedAt, DueAt: evidence.DueAt,
		Status: string(evidence.Status), ReasonCode: evidence.ReasonCode,
	}
}

func heldBaselineEvidenceBody(evidence automations.HeldBaselineEvidence) HeldBaselineEvidenceBody {
	return HeldBaselineEvidenceBody{
		TriggerID: string(evidence.TriggerID),
		StartedAt: evidence.StartedAt,
		DueAt:     evidence.DueAt,
		Value:     evidence.Value,
		Threshold: evidence.Threshold,
		Baseline: BaselineEvidenceBody{
			HourStart: evidence.Baseline.HourStart,
			Center:    evidence.Baseline.Center,
			Spread:    evidence.Baseline.Spread,
			Samples:   evidence.Baseline.Samples,
			From:      evidence.Baseline.From,
		},
	}
}
