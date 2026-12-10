package telemetry

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

// eventAttribute is the log field that names a record's stable event, such as
// "command.created"; see docs/guides/logging.md.
const eventAttribute = "event"

// eventNameProcessor copies a record's event field into the OTel event name,
// so backends that index event names, such as ClickStack's EventName column,
// can filter on Hearth's event taxonomy. It runs before the batch processor.
type eventNameProcessor struct{}

func (eventNameProcessor) OnEmit(_ context.Context, record *sdklog.Record) error {
	if record.EventName() != "" {
		return nil
	}
	record.WalkAttributes(func(attr attribute.KeyValue) bool {
		if string(attr.Key) != eventAttribute {
			return true
		}
		if name := attr.Value.AsString(); name != "" {
			record.SetEventName(name)
		}
		return false
	})
	return nil
}

// Enabled leaves the decision to the export processor: naming a record is
// never a reason to emit one.
func (eventNameProcessor) Enabled(context.Context, sdklog.EnabledParameters) bool { return false }

func (eventNameProcessor) Shutdown(context.Context) error   { return nil }
func (eventNameProcessor) ForceFlush(context.Context) error { return nil }
