// command.go owns ordinary Command admission, per-upstream FIFO dispatch, and evidence linking.
// Covers use the nonblocking-target dispatch policy in cover.go. ESPHome commands have no acknowledgement:
// a successful frame write permits acceptance; State on the same live subscription supplies linked evidence.

package esphome

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/adapters/esphome/provider/nativeapi"
	"github.com/mholtzscher/hearth/sdk/adapter"
	contractbrightnessv1 "github.com/mholtzscher/hearth/sdk/entitytypes/brightnessv1"
	contractcolorrgbv1 "github.com/mholtzscher/hearth/sdk/entitytypes/colorrgbv1"
	contractenumsettingv1 "github.com/mholtzscher/hearth/sdk/entitytypes/enumsettingv1"
	contractpowerv1 "github.com/mholtzscher/hearth/sdk/entitytypes/powerv1"
)

const (
	operationSet = "set"
	// commandQueueLimit bounds Commands for one upstream entity, including the active one.
	commandQueueLimit = 16
	// commandWriteTimeout bounds one command frame write.
	commandWriteTimeout = 2 * time.Second
	// commandDeadlineCode is the fixed code for a write that outlived the
	// Command deadline rather than the write timeout.
	commandDeadlineCode = "command_deadline"
)

// commandRequest is one Command submitted by the SDK handler goroutine. The worker always answers it once.
type commandRequest struct {
	command   adapter.Command
	responder adapter.Responder
	deadline  time.Time
	// queuedAt is when the worker admitted the Command, before any queue wait.
	queuedAt time.Time
	// handlerContext is the SDK handler's context, so even a relayed write joins the Command's trace.
	handlerContext context.Context
	result         chan error
}

func (request *commandRequest) finish(err error) { request.result <- err }

// commandAttempt is one admitted Command and its translated upstream request.
type commandAttempt struct {
	request  *commandRequest
	route    boundRoute
	target   json.RawMessage
	native   nativeapi.Command
	evidence adapter.CommandEvidence
	token    uint64
	timer    *time.Timer
}

func (attempt *commandAttempt) stopTimer() {
	if attempt.timer != nil {
		attempt.timer.Stop()
	}
}

// commandQueue serializes Commands for one upstream entity. A light's power and brightness Entities share one queue.
type commandQueue struct {
	active *commandAttempt
	queued []*commandAttempt
}

// submit hands a Command to the worker and waits for its acceptance or rejection. Evidence publication continues
// after submit returns.
func (w *worker) submit(ctx context.Context, command adapter.Command, responder adapter.Responder) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(commandWriteTimeout)
	}
	request := &commandRequest{
		command: command, responder: responder, deadline: deadline, queuedAt: time.Now(),
		handlerContext: ctx, result: make(chan error, 1),
	}
	select {
	case w.commands <- request:
	case <-w.done:
		return responder.RejectUnavailable("ESPHome adapter is stopping")
	case <-ctx.Done():
		return responder.RejectUnavailable("Command expired before dispatch")
	}
	return <-request.result
}

// handleCommand admits one Command into its upstream queue.
func (w *worker) handleCommand(ctx context.Context, gen *generation, request *commandRequest) error {
	if err := gen.conn.Err(); err != nil {
		request.finish(request.responder.RejectUnavailable("ESPHome device disconnected"))
		return err
	}
	route, found := gen.byEntityID[request.command.EntityID]
	if !found {
		request.finish(request.responder.RejectUnavailable("Entity is not available on the connected ESPHome device"))
		return nil
	}
	if route.Kind == routeCover {
		return w.handleCoverCommand(ctx, gen, route, request)
	}
	if route.Kind != routeThermostat && request.command.OperationName != operationSet {
		request.finish(request.responder.Reject("unsupported operation"))
		return nil
	}
	target, native, err := prepareEntityCommand(route, request.command.OperationName, request.command.Parameters)
	if err != nil {
		request.finish(request.responder.Reject("invalid set parameters"))
		return nil //nolint:nilerr // The rejection is the outcome; the Command is not a worker failure.
	}
	queue := gen.queues[route.Upstream]
	if queue == nil {
		queue = &commandQueue{}
		gen.queues[route.Upstream] = queue
	}
	pending := len(queue.queued)
	if queue.active != nil {
		pending++
	}
	if pending >= commandQueueLimit {
		request.finish(request.responder.RejectUnavailable("too many pending Commands for this ESPHome entity"))
		return nil
	}
	queue.queued = append(queue.queued, &commandAttempt{request: request, route: route, target: target, native: native})
	if queue.active == nil {
		return w.startNext(ctx, gen, queue)
	}
	return nil
}

// startNext dispatches queued attempts until one awaits evidence, the queue empties, or a write fails.
func (w *worker) startNext(ctx context.Context, gen *generation, queue *commandQueue) error {
	for queue.active == nil && len(queue.queued) > 0 {
		attempt := queue.queued[0]
		queue.queued = queue.queued[1:]
		if !time.Now().Before(attempt.request.deadline) {
			attempt.request.finish(attempt.request.responder.RejectUnavailable("Command expired while queued"))
			continue
		}
		if reason := effectDispatchRejection(gen, attempt.route); reason != "" {
			attempt.request.finish(attempt.request.responder.RejectUnavailable(reason))
			continue
		}
		if err := writeCommand(ctx, gen, attempt); err != nil {
			// The connection fails itself on a write error; the serve loop ends the generation next.
			attempt.request.finish(attempt.request.responder.RejectUnavailable("ESPHome command write failed"))
			return err
		}
		evidence, err := attempt.request.responder.Accept()
		attempt.request.finish(err)
		if err != nil {
			continue
		}
		attempt.evidence = evidence
		if cached, known := gen.cache[attempt.route.EntityID]; known &&
			attempt.matches(cached.Value) {
			if publishEvidenceErr := w.publishEvidence(ctx, attempt, cached); publishEvidenceErr != nil {
				return publishEvidenceErr
			}
			continue
		}
		w.nextToken++
		attempt.token = w.nextToken
		attempt.timer = w.expireAt(attempt.request.deadline, attempt.token)
		queue.active = attempt
	}
	return nil
}

// writeCommand sends one native-API Command frame under the worker's context,
// so stopping the worker still aborts it, with its span parented by the
// Command handler's span.
func writeCommand(ctx context.Context, gen *generation, attempt *commandAttempt) error {
	if attempt.request.handlerContext != nil {
		ctx = trace.ContextWithSpan(ctx, trace.SpanFromContext(attempt.request.handlerContext))
	}
	writeContext, span := adapter.StartCycle(ctx, "adapter.command.write",
		attribute.String("hearth.entity.id", attempt.route.EntityID),
	)
	if !attempt.request.queuedAt.IsZero() {
		span.SetAttributes(attribute.Int64(
			"hearth.command.queued_ms",
			time.Since(attempt.request.queuedAt).Milliseconds(),
		))
	}
	deadline := earlierDeadline(attempt.request.deadline, time.Now().Add(commandWriteTimeout))
	sendContext, cancel := context.WithDeadline(writeContext, deadline)
	err := gen.conn.Send(sendContext, attempt.native)
	cancel()
	switch {
	case err == nil:
		adapter.EndCycle(span, "")
	case errors.Is(err, context.DeadlineExceeded) && deadline.Equal(attempt.request.deadline):
		// The Command's own deadline ended the write, so the Command expired
		// before the frame could be confirmed.
		adapter.EndCycleModeled(span, commandDeadlineCode)
	default:
		adapter.EndCycle(span, "command_write_failed")
	}
	return err
}

// ESPHome discards effect changes while off. Check at dispatch, after earlier FIFO work has refreshed the cache.
func effectDispatchRejection(gen *generation, route boundRoute) string {
	if route.Kind != routeLightEffect {
		return ""
	}
	for _, sibling := range gen.byUpstream[route.Upstream] {
		if sibling.Kind != routeLightPower {
			continue
		}
		if state, known := gen.cache[sibling.EntityID]; known {
			if string(state.Value) == "true" {
				return ""
			}
			return "turn the ESPHome light on before selecting an effect"
		}
	}
	return "ESPHome light state is not known yet"
}

// publishLinked publishes a push through the active attempt's evidence and resolves the attempt on a match.
func (w *worker) publishLinked(
	ctx context.Context,
	queue *commandQueue,
	observation adapter.Observation,
) error {
	attempt := queue.active
	if !time.Now().Before(attempt.request.deadline) {
		return w.publishAfterExpiry(ctx, queue, observation)
	}
	if _, err := attempt.evidence.PublishObservation(ctx, observation); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil &&
			!time.Now().Before(attempt.request.deadline) {
			return w.publishAfterExpiry(ctx, queue, observation)
		}
		return &sessionError{operation: "publish linked observation", err: err}
	}
	if !attempt.matches(observation.Value) {
		return nil
	}
	attempt.stopTimer()
	queue.active = nil
	return nil
}

// publishEvidence links the cached State of a live subscription. Firmware may send no push for an unchanged value,
// so the cache retains the last report from the current subscription, not a new physical measurement.
func (w *worker) publishEvidence(ctx context.Context, attempt *commandAttempt, observation adapter.Observation) error {
	if _, err := attempt.evidence.PublishObservation(ctx, observation); err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil &&
			!time.Now().Before(attempt.request.deadline) {
			if _, publishErr := w.adapter.session.PublishObservation(ctx, observation); publishErr != nil {
				return w.publicationFailure(ctx, publishErr)
			}
			return nil
		}
		return &sessionError{operation: "publish linked observation", err: err}
	}
	return nil
}

// publishAfterExpiry preserves a late State report without linking it to an expired Command.
func (w *worker) publishAfterExpiry(
	ctx context.Context,
	queue *commandQueue,
	observation adapter.Observation,
) error {
	queue.active.stopTimer()
	queue.active = nil
	if _, err := w.adapter.session.PublishObservation(ctx, observation); err != nil {
		return w.publicationFailure(ctx, err)
	}
	return nil
}

func earlierDeadline(first, second time.Time) time.Time {
	if first.Before(second) {
		return first
	}
	return second
}

func (attempt *commandAttempt) matches(value json.RawMessage) bool {
	if attempt.route.Kind == routeThermostat {
		return thermostatSatisfied(attempt.request.command.OperationName, attempt.target, value)
	}
	return stateMatches(attempt.route.Kind, value, attempt.target)
}

func prepareEntityCommand(
	route boundRoute, operation string, parameters json.RawMessage,
) (json.RawMessage, nativeapi.Command, error) {
	if route.Kind == routeThermostat {
		return prepareThermostatCommand(route, operation, parameters)
	}
	return prepareSet(route, parameters)
}

// handleExpiry drops an awaiting attempt whose deadline passed and starts the next one.
func (w *worker) handleExpiry(ctx context.Context, gen *generation, token uint64) error {
	for upstream, attempts := range gen.coverTargets {
		for index, attempt := range attempts {
			if attempt.token == token {
				attempt.stopTimer()
				gen.coverTargets[upstream] = append(attempts[:index], attempts[index+1:]...)
				return nil
			}
		}
	}
	for _, queue := range gen.queues {
		if queue.active != nil && queue.active.token == token {
			queue.active = nil
			return w.startNext(ctx, gen, queue)
		}
	}
	return nil
}

// expireAt delivers token to the worker at deadline, unless the worker has stopped.
func (w *worker) expireAt(deadline time.Time, token uint64) *time.Timer {
	return time.AfterFunc(time.Until(deadline), func() {
		select {
		case w.expired <- token:
		case <-w.done:
		}
	})
}

// prepareSet decodes set parameters for the route and builds the target State and upstream request.
func prepareSet(route boundRoute, parameters json.RawMessage) (json.RawMessage, nativeapi.Command, error) {
	key, deviceID := route.Upstream.Key, route.Upstream.DeviceID
	switch route.Kind {
	case routeNumber, routeSelect:
		return prepareSettingSet(route, parameters)
	case routeLock:
		return prepareLockSet(route, parameters)
	case routeSwitchPower, routeLightPower:
		decoded, err := decodePowerSetParameters(parameters)
		if err != nil {
			return nil, nil, err
		}
		target, _ := json.Marshal(decoded.Value)
		if route.Kind == routeSwitchPower {
			return target, nativeapi.SwitchCommand{Key: key, DeviceID: deviceID, On: decoded.Value}, nil
		}
		return target, nativeapi.LightCommand{Key: key, DeviceID: deviceID, On: &decoded.Value}, nil
	case routeLightBrightness:
		decoded, err := decodeBrightnessSetParameters(parameters)
		if err != nil {
			return nil, nil, err
		}
		target, _ := json.Marshal(decoded.Value)
		if decoded.Value == 0 {
			return target, nativeapi.LightCommand{Key: key, DeviceID: deviceID, On: new(false)}, nil
		}
		brightness := float64(decoded.Value) / 100 //nolint:mnd // Percent to the device's 0..1 scale.
		return target, nativeapi.LightCommand{Key: key, DeviceID: deviceID, On: new(true), Brightness: &brightness}, nil
	case routeLightColor:
		decoded, err := decodeColorSetParameters(parameters)
		if err != nil {
			return nil, nil, err
		}
		target, _ := json.Marshal(contractcolorrgbv1.State{
			Active: true, Red: decoded.Red, Green: decoded.Green, Blue: decoded.Blue,
		})
		rgb := nativeapi.RGB{Red: float64(decoded.Red) / rgbChannelMaximum,
			Green: float64(decoded.Green) / rgbChannelMaximum, Blue: float64(decoded.Blue) / rgbChannelMaximum}
		colorBrightness := max(rgb.Red, rgb.Green, rgb.Blue)
		return target, nativeapi.LightCommand{
			Key:             key,
			DeviceID:        deviceID,
			RGB:             &rgb,
			ColorBrightness: &colorBrightness,
		}, nil
	case routeLightEffect:
		decoded, err := decodeEffectSetParameters(route, parameters)
		if err != nil {
			return nil, nil, err
		}
		target, _ := json.Marshal(decoded.Value)
		return target, nativeapi.LightCommand{Key: key, DeviceID: deviceID, Effect: &decoded.Value}, nil
	case routeTemperature,
		routeHumidity,
		routePressure,
		routeNumeric,
		routeBinary,
		routeText,
		routeCover,
		routeThermostat:
		fallthrough
	default:
		return nil, nil, errors.New("esphome: Entity has no set operation")
	}
}

func decodeColorSetParameters(parameters json.RawMessage) (contractcolorrgbv1.SetParameters, error) {
	codecs, err := contractcolorrgbv1.Compile()
	if err != nil {
		return contractcolorrgbv1.SetParameters{}, err
	}
	decoded, _, err := codecs.SetParameters.Decode(parameters)
	if err == nil {
		support := colorSupport()
		err = contractcolorrgbv1.ValidateSetParameters(support, support.Operations.Set, decoded)
	}
	return decoded, err
}

func decodeEffectSetParameters(
	route boundRoute,
	parameters json.RawMessage,
) (contractenumsettingv1.SetParameters, error) {
	codecs, err := contractenumsettingv1.Compile()
	if err != nil {
		return contractenumsettingv1.SetParameters{}, err
	}
	decoded, _, err := codecs.SetParameters.Decode(parameters)
	if err == nil {
		err = contractenumsettingv1.ValidateSetParameters(route.Effect, route.Effect.Operations.Set, decoded)
	}
	return decoded, err
}

func decodePowerSetParameters(parameters json.RawMessage) (contractpowerv1.SetParameters, error) {
	codecs, err := contractpowerv1.Compile()
	if err != nil {
		return contractpowerv1.SetParameters{}, err
	}
	decoded, _, err := codecs.SetParameters.Decode(parameters)
	if err == nil {
		err = contractpowerv1.ValidateSetParameters(powerSupport(), contractpowerv1.SetSupport{}, decoded)
	}
	return decoded, err
}

func decodeBrightnessSetParameters(parameters json.RawMessage) (contractbrightnessv1.SetParameters, error) {
	codecs, err := contractbrightnessv1.Compile()
	if err != nil {
		return contractbrightnessv1.SetParameters{}, err
	}
	decoded, _, err := codecs.SetParameters.Decode(parameters)
	if err == nil {
		support := brightnessSupport()
		err = contractbrightnessv1.ValidateSetParameters(support, support.Operations.Set, decoded)
	}
	return decoded, err
}
