package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/adapters/sqlite/dbsqlc"
)

func (repository *AdapterRepository) ClaimAdapterRuntime(
	ctx context.Context,
	write adapters.ClaimRuntimeWrite,
) error {
	if err := adapters.ValidateClaimRuntimeWrite(write); err != nil {
		return err
	}
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin Adapter runtime claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := repository.queries.WithTx(tx)

	repeated, err := repeatedRuntimeClaim(ctx, queries, write)
	if err != nil {
		return err
	}
	if repeated {
		return nil
	}
	instance, err := claimAdapterInstance(ctx, queries, write)
	if err != nil {
		return err
	}
	if activeErr := rejectActiveRuntimeClaim(ctx, queries, instance); activeErr != nil {
		return activeErr
	}

	if insertErr := queries.InsertRuntime(ctx, dbsqlc.InsertRuntimeParams{
		RuntimeID: string(write.RuntimeID), AdapterID: write.AdapterID,
		SoftwareName: write.SoftwareName, SoftwareVersion: write.SoftwareVersion,
		ClaimedAt: formatTime(write.ClaimedAt), LeaseExpiresAt: formatTime(write.LeaseExpiresAt),
	}); insertErr != nil {
		return fmt.Errorf("insert Adapter runtime: %w", insertErr)
	}
	if updateErr := queries.UpdateAdapterCurrentHealth(ctx, dbsqlc.UpdateAdapterCurrentHealthParams{
		ActiveRuntimeID:  nullableText(string(write.RuntimeID)),
		HealthRuntimeID:  nullableText(string(write.RuntimeID)),
		HealthStatus:     string(adapters.AdapterHealthUnknown),
		HealthReasonCode: nullableText("hearth.awaiting_health"),
		HealthSource:     healthSourceCore,
		HealthSince:      formatTime(write.ClaimedAt),
		HealthEvidenceAt: formatTime(write.ClaimedAt),
		AdapterID:        write.AdapterID,
	}); updateErr != nil {
		return fmt.Errorf("activate Adapter runtime: %w", updateErr)
	}
	if transitionErr := appendAdapterHealthTransition(ctx, queries, dbsqlc.InsertHealthTransitionParams{
		ResourceKind: healthResourceAdapter, AdapterID: write.AdapterID,
		RuntimeID:  nullableText(string(write.RuntimeID)),
		Status:     string(adapters.AdapterHealthUnknown),
		Source:     healthSourceCore,
		ReasonCode: nullableText("hearth.awaiting_health"),
		ObservedAt: formatTime(write.ClaimedAt),
	}); transitionErr != nil {
		return transitionErr
	}
	if commitErr := tx.Commit(); commitErr != nil {
		return fmt.Errorf("commit Adapter runtime claim: %w", commitErr)
	}
	return nil
}

func repeatedRuntimeClaim(
	ctx context.Context,
	queries *dbsqlc.Queries,
	write adapters.ClaimRuntimeWrite,
) (bool, error) {
	previous, err := queries.GetRuntime(ctx, dbsqlc.GetRuntimeParams{RuntimeID: string(write.RuntimeID)})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get claim retry: %w", err)
	}
	if previous.AdapterID != write.AdapterID || previous.SoftwareName != write.SoftwareName ||
		previous.SoftwareVersion != write.SoftwareVersion {
		return false, fmt.Errorf(
			"%w: runtime ID was already used with different Adapter metadata",
			adapters.ErrRuntimeClaimConflict,
		)
	}
	instance, err := queries.GetAdapterInstance(ctx, dbsqlc.GetAdapterInstanceParams{AdapterID: write.AdapterID})
	if err != nil {
		return false, fmt.Errorf("get Adapter instance for claim retry: %w", err)
	}
	if previous.EndedAt.Valid || !instance.ActiveRuntimeID.Valid ||
		instance.ActiveRuntimeID.String != string(write.RuntimeID) {
		return false, fmt.Errorf("%w: runtime is no longer active", adapters.ErrRuntimeClaimConflict)
	}
	return true, nil
}

func claimAdapterInstance(
	ctx context.Context,
	queries *dbsqlc.Queries,
	write adapters.ClaimRuntimeWrite,
) (dbsqlc.AdapterInstance, error) {
	instance, err := queries.GetAdapterInstance(ctx, dbsqlc.GetAdapterInstanceParams{AdapterID: write.AdapterID})
	if err == nil {
		if instance.RetiredAt.Valid {
			if clearErr := queries.ClearAdapterRetirement(
				ctx,
				dbsqlc.ClearAdapterRetirementParams{AdapterID: write.AdapterID},
			); clearErr != nil {
				return dbsqlc.AdapterInstance{}, fmt.Errorf("clear Adapter retirement: %w", clearErr)
			}
			instance.RetiredAt = sql.NullString{}
		}
		return instance, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return dbsqlc.AdapterInstance{}, fmt.Errorf("get Adapter instance for claim: %w", err)
	}
	if createErr := queries.CreateAdapterInstance(ctx, dbsqlc.CreateAdapterInstanceParams{
		AdapterID:        write.AdapterID,
		HealthStatus:     string(adapters.AdapterHealthUnknown),
		HealthReasonCode: nullableText("hearth.awaiting_health"),
		HealthSource:     healthSourceCore,
		HealthSince:      formatTime(write.ClaimedAt),
		HealthEvidenceAt: formatTime(write.ClaimedAt),
	}); createErr != nil {
		return dbsqlc.AdapterInstance{}, fmt.Errorf("create Adapter instance: %w", createErr)
	}
	instance, err = queries.GetAdapterInstance(ctx, dbsqlc.GetAdapterInstanceParams{AdapterID: write.AdapterID})
	if err != nil {
		return dbsqlc.AdapterInstance{}, fmt.Errorf("get created Adapter instance: %w", err)
	}
	return instance, nil
}

func rejectActiveRuntimeClaim(
	ctx context.Context,
	queries *dbsqlc.Queries,
	instance dbsqlc.AdapterInstance,
) error {
	if !instance.ActiveRuntimeID.Valid {
		return nil
	}
	active, err := queries.GetRuntime(ctx, dbsqlc.GetRuntimeParams{
		RuntimeID: instance.ActiveRuntimeID.String,
	})
	if err != nil {
		return fmt.Errorf("get active Adapter runtime: %w", err)
	}
	leaseExpiresAt, err := parseTime(active.LeaseExpiresAt)
	if err != nil {
		return fmt.Errorf("parse active Adapter runtime lease expiry: %w", err)
	}
	return &adapters.AdapterActiveError{RetryAfter: leaseExpiresAt}
}

func (repository *AdapterRepository) RecordAdapterHeartbeat(
	ctx context.Context,
	write adapters.HeartbeatWrite,
) (adapters.HeartbeatResult, error) {
	write, err := adapters.NormalizeHeartbeatWrite(write)
	if err != nil {
		return adapters.HeartbeatResult{}, err
	}
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return adapters.HeartbeatResult{}, fmt.Errorf("begin Adapter heartbeat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := repository.queries.WithTx(tx)
	instance, err := activeAdapterInstance(ctx, queries, write.AdapterID, write.RuntimeID)
	if err != nil {
		return adapters.HeartbeatResult{}, err
	}
	if write.ExternalStatus == adapters.AdapterHealthUnknown &&
		instance.HealthStatus != string(adapters.AdapterHealthUnknown) {
		return adapters.HeartbeatResult{}, fmt.Errorf(
			"%w: adapter health cannot return to unknown in one runtime",
			adapters.ErrInvalidHealthTransition,
		)
	}
	rows, err := queries.UpdateRuntimeHeartbeat(ctx, dbsqlc.UpdateRuntimeHeartbeatParams{
		LastHeartbeatAt: formatNullableTime(write.ReceivedAt), LeaseExpiresAt: formatTime(write.LeaseExpiresAt),
		RuntimeID: string(write.RuntimeID), AdapterID: write.AdapterID,
	})
	if err != nil {
		return adapters.HeartbeatResult{}, fmt.Errorf("renew Adapter heartbeat lease: %w", err)
	}
	if rows != 1 {
		return adapters.HeartbeatResult{}, adapters.ErrRuntimeFenced
	}

	reason := effectiveHeartbeatReason(write)
	changed := healthChanged(instance, write.ExternalStatus, reason)
	since := write.ReceivedAt
	if !changed {
		since, err = parseTime(instance.HealthSince)
		if err != nil {
			return adapters.HeartbeatResult{}, fmt.Errorf("parse Adapter health since: %w", err)
		}
	}
	if updateErr := queries.UpdateAdapterCurrentHealth(ctx, dbsqlc.UpdateAdapterCurrentHealthParams{
		ActiveRuntimeID:        nullableText(string(write.RuntimeID)),
		HealthRuntimeID:        nullableText(string(write.RuntimeID)),
		HealthStatus:           string(write.ExternalStatus),
		HealthReasonCode:       nullableReasonCode(reason),
		HealthSource:           healthSourceAdapter,
		HealthSince:            formatTime(since),
		HealthEvidenceAt:       formatTime(write.ReceivedAt),
		HealthSourceObservedAt: formatNullableTime(write.SourceObservedAt),
		AdapterID:              write.AdapterID,
	}); updateErr != nil {
		return adapters.HeartbeatResult{}, fmt.Errorf("update Adapter heartbeat health: %w", updateErr)
	}
	if changed {
		if transitionErr := appendAdapterHealthTransition(ctx, queries, dbsqlc.InsertHealthTransitionParams{
			ResourceKind:     healthResourceAdapter,
			AdapterID:        write.AdapterID,
			RuntimeID:        nullableText(string(write.RuntimeID)),
			Status:           string(write.ExternalStatus),
			Source:           healthSourceAdapter,
			ReasonCode:       nullableReasonCode(reason),
			SourceObservedAt: formatNullableTime(write.SourceObservedAt),
			ObservedAt:       formatTime(write.ReceivedAt),
		}); transitionErr != nil {
			return adapters.HeartbeatResult{}, transitionErr
		}
	}
	if commitErr := tx.Commit(); commitErr != nil {
		return adapters.HeartbeatResult{}, fmt.Errorf("commit Adapter heartbeat: %w", commitErr)
	}
	return adapters.HeartbeatResult{LeaseExpiresAt: write.LeaseExpiresAt.UTC()}, nil
}

func effectiveHeartbeatReason(write adapters.HeartbeatWrite) *adapters.HealthReason {
	if write.ExternalStatus == adapters.AdapterHealthUnknown {
		return &adapters.HealthReason{Code: "hearth.awaiting_health"}
	}
	return adapters.CopyHealthReason(write.Reason)
}

func (repository *AdapterRepository) ReleaseAdapterRuntime(
	ctx context.Context,
	write adapters.ReleaseRuntimeWrite,
) error {
	if err := adapters.ValidateReleaseRuntimeWrite(write); err != nil {
		return err
	}
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin Adapter runtime release: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := repository.queries.WithTx(tx)
	runtime, err := queries.GetRuntime(ctx, dbsqlc.GetRuntimeParams{RuntimeID: string(write.RuntimeID)})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && runtime.AdapterID != write.AdapterID) {
		return adapters.ErrRuntimeFenced
	}
	if err != nil {
		return fmt.Errorf("get Adapter runtime for release: %w", err)
	}
	if runtime.EndedAt.Valid {
		latest, latestErr := queries.GetLatestRuntimeForAdapter(ctx, dbsqlc.GetLatestRuntimeForAdapterParams{
			AdapterID: write.AdapterID,
		})
		if latestErr != nil {
			return fmt.Errorf("get latest Adapter runtime: %w", latestErr)
		}
		if runtime.EndReason.String != "stopped" || latest.RuntimeID != runtime.RuntimeID {
			return adapters.ErrRuntimeFenced
		}
		return nil
	}
	instance, err := activeAdapterInstance(ctx, queries, write.AdapterID, write.RuntimeID)
	if err != nil {
		return err
	}
	if rows, endErr := queries.EndRuntime(ctx, dbsqlc.EndRuntimeParams{
		EndedAt: formatNullableTime(write.ReleasedAt), EndReason: nullableText("stopped"),
		RuntimeID: string(write.RuntimeID), AdapterID: write.AdapterID,
	}); endErr != nil {
		return fmt.Errorf("end released Adapter runtime: %w", endErr)
	} else if rows != 1 {
		return adapters.ErrRuntimeFenced
	}
	if transitionErr := setOfflineAdapterHealth(
		ctx, queries, instance, runtime, write.ReleasedAt, "hearth.stopped",
	); transitionErr != nil {
		return transitionErr
	}
	if commitErr := tx.Commit(); commitErr != nil {
		return fmt.Errorf("commit Adapter runtime release: %w", commitErr)
	}
	return nil
}

func (repository *AdapterRepository) ExpireAdapterLeases(
	ctx context.Context,
	write adapters.ExpireLeasesWrite,
) error {
	if err := adapters.ValidateUTCTime(write.ExpiresAt); err != nil {
		return err
	}
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return fmt.Errorf("begin Adapter lease expiry: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := repository.queries.WithTx(tx)
	runtimes, err := queries.ListExpiredRuntimes(ctx, dbsqlc.ListExpiredRuntimesParams{
		ExpiresAt: formatTime(write.ExpiresAt),
	})
	if err != nil {
		return fmt.Errorf("list expired Adapter runtimes: %w", err)
	}
	for _, runtime := range runtimes {
		instance, instanceErr := queries.GetAdapterInstance(ctx, dbsqlc.GetAdapterInstanceParams{
			AdapterID: runtime.AdapterID,
		})
		if instanceErr != nil {
			return fmt.Errorf("get Adapter for lease expiry: %w", instanceErr)
		}
		if !instance.ActiveRuntimeID.Valid || instance.ActiveRuntimeID.String != runtime.RuntimeID {
			continue
		}
		if expireErr := expireRuntime(ctx, queries, instance, runtime, write.ExpiresAt); expireErr != nil {
			return expireErr
		}
	}
	if commitErr := tx.Commit(); commitErr != nil {
		return fmt.Errorf("commit Adapter lease expiry: %w", commitErr)
	}
	return nil
}

func expireRuntime(
	ctx context.Context,
	queries *dbsqlc.Queries,
	instance dbsqlc.AdapterInstance,
	runtime dbsqlc.AdapterRuntime,
	expiredAt time.Time,
) error {
	rows, err := queries.EndRuntime(ctx, dbsqlc.EndRuntimeParams{
		EndedAt: formatNullableTime(expiredAt), EndReason: nullableText("heartbeat_expired"),
		RuntimeID: runtime.RuntimeID, AdapterID: runtime.AdapterID,
	})
	if err != nil {
		return fmt.Errorf("end expired Adapter runtime: %w", err)
	}
	if rows != 1 {
		return adapters.ErrRuntimeFenced
	}
	return setOfflineAdapterHealth(ctx, queries, instance, runtime, expiredAt, "hearth.heartbeat_expired")
}

func setOfflineAdapterHealth(
	ctx context.Context,
	queries *dbsqlc.Queries,
	instance dbsqlc.AdapterInstance,
	runtime dbsqlc.AdapterRuntime,
	observedAt time.Time,
	reasonCode string,
) error {
	changed := instance.HealthStatus != string(adapters.AdapterHealthUnhealthy) ||
		instance.HealthReasonCode.String != reasonCode
	since := observedAt
	if !changed {
		var err error
		since, err = parseTime(instance.HealthSince)
		if err != nil {
			return fmt.Errorf("parse Adapter health since: %w", err)
		}
	}
	if updateErr := queries.UpdateAdapterCurrentHealth(ctx, dbsqlc.UpdateAdapterCurrentHealthParams{
		HealthRuntimeID:  nullableText(runtime.RuntimeID),
		HealthStatus:     string(adapters.AdapterHealthUnhealthy),
		HealthReasonCode: nullableText(reasonCode),
		HealthSource:     healthSourceCore,
		HealthSince:      formatTime(since),
		HealthEvidenceAt: formatTime(observedAt),
		AdapterID:        instance.AdapterID,
	}); updateErr != nil {
		return fmt.Errorf("mark Adapter runtime offline: %w", updateErr)
	}
	if !changed {
		return nil
	}
	return appendAdapterHealthTransition(ctx, queries, dbsqlc.InsertHealthTransitionParams{
		ResourceKind: healthResourceAdapter,
		AdapterID:    instance.AdapterID,
		RuntimeID:    nullableText(runtime.RuntimeID),
		Status:       string(adapters.AdapterHealthUnhealthy),
		Source:       healthSourceCore,
		ReasonCode:   nullableText(reasonCode),
		ObservedAt:   formatTime(observedAt),
	})
}

func activeAdapterInstance(
	ctx context.Context,
	queries *dbsqlc.Queries,
	adapterID string,
	runtimeID adapters.RuntimeID,
) (dbsqlc.AdapterInstance, error) {
	instance, err := queries.GetAdapterInstance(ctx, dbsqlc.GetAdapterInstanceParams{AdapterID: adapterID})
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!instance.ActiveRuntimeID.Valid ||
		instance.ActiveRuntimeID.String != string(runtimeID))) {
		return dbsqlc.AdapterInstance{}, adapters.ErrRuntimeFenced
	}
	if err != nil {
		return dbsqlc.AdapterInstance{}, fmt.Errorf("get active Adapter runtime: %w", err)
	}
	return instance, nil
}

func healthChanged(
	instance dbsqlc.AdapterInstance,
	status adapters.AdapterHealthStatus,
	reason *adapters.HealthReason,
) bool {
	return instance.HealthStatus != string(status) ||
		instance.HealthReasonCode.String != healthReasonCode(reason)
}
