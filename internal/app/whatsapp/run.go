package whatsapp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	whatsappadapter "github.com/mholtzscher/hearth/internal/adapters/whatsapp"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

func Run(ctx context.Context, config Config, logger *slog.Logger) error {
	return run(ctx, config, logger, nil)
}

func run(ctx context.Context, config Config, logger *slog.Logger, transport http.RoundTripper) (result error) {
	defer func() {
		if ctx.Err() != nil && (errors.Is(result, context.Canceled) || errors.Is(result, context.DeadlineExceeded)) {
			result = nil
		}
	}()
	if err := config.Validate(); err != nil {
		return err
	}
	token, err := readToken(config.TokenFile)
	if err != nil {
		return err
	}
	client, err := whatsappadapter.New(token, config.RecipientID, config.Destination.Key, transport)
	if err != nil {
		return err
	}
	session, err := adapter.Connect(ctx, adapter.Config{AdapterID: config.AdapterID,
		SoftwareName: "hearth-adapter-whatsapp", SoftwareVersion: "0.1.0", NATSURL: config.NATSURL, Logger: logger})
	if err != nil {
		return err
	}
	defer func() { _ = session.Close() }()
	server, err := session.StartNotificationServer(
		ctx,
		func(sendCtx context.Context, request adapter.NotificationRequest) adapter.NotificationOutcome {
			return client.Send(sendCtx, request.LocalKey, request.Message)
		},
	)
	if err != nil {
		return err
	}
	// The standard HTTP transport obeys cancellation and the absolute send deadline.
	// Close the notification server before the Session: it joins the admitted
	// handler and therefore the provider RoundTrip, so runtime ownership is not
	// released while a send can still reach the provider.
	defer func() { _ = server.Close(context.WithoutCancel(ctx)) }()
	name := config.Destination.Name
	if _, err = session.RegisterNotificationDestination(ctx, config.Destination.Key, name); err != nil {
		return err
	}
	if err = session.SetHealth(
		ctx,
		adapter.HealthReport{Status: adapter.HealthHealthy, SourceObservedAt: time.Now().UTC()},
	); err != nil {
		return err
	}
	return session.Wait(ctx)
}
