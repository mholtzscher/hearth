// Package sqlite implements notification persistence and transactional runtime fencing.
package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/notifications"
	"github.com/mholtzscher/hearth/internal/modules/notifications/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
)

type Repository struct {
	database  *sql.DB
	queries   *dbsqlc.Queries
	completed notifications.AttemptCompleted
}

// NewRepository builds the Notification store. The completion hook is required
// because this repository owns attempt terminal writes; callers that do not
// observe them pass notifications.DiscardAttemptCompleted.
func NewRepository(database *sql.DB, completed notifications.AttemptCompleted) *Repository {
	if completed == nil {
		panic("notifications: AttemptCompleted hook is required")
	}
	return &Repository{database: database, queries: dbsqlc.New(database), completed: completed}
}

var _ notifications.Repository = (*Repository)(nil)

// attemptCompletions collects terminal Attempts written inside one transaction
// so they are reported only after Commit succeeds.
type attemptCompletions = telemetry.Changed[notifications.Attempt]

func (r *Repository) transaction(
	ctx context.Context,
	fn func(*dbsqlc.Queries, *attemptCompletions) error,
) error {
	tx, err := r.database.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	completions := &attemptCompletions{}
	if err = fn(r.queries.WithTx(tx), completions); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	completions.Report(ctx, "notifications", r.completed)
	return nil
}
func (r *Repository) Register(ctx context.Context, in notifications.Registration) (notifications.Destination, error) {
	in, err := notifications.PrepareRegistration(in)
	if err != nil {
		return notifications.Destination{}, err
	}
	var destination notifications.Destination
	err = r.transaction(ctx, func(q *dbsqlc.Queries, _ *attemptCompletions) error {
		_, err = q.ActiveRuntime(ctx, dbsqlc.ActiveRuntimeParams{AdapterID: in.AdapterID, RuntimeID: in.RuntimeID})
		if errors.Is(err, sql.ErrNoRows) {
			return notifications.ErrStaleRuntime
		}
		if err != nil {
			return err
		}
		id, mintErr := notifications.NewDestinationID()
		if mintErr != nil {
			return mintErr
		}
		if err = q.UpsertDestination(
			ctx,
			dbsqlc.UpsertDestinationParams{
				ID:        string(id),
				AdapterID: in.AdapterID,
				LocalKey:  in.Key,
				RuntimeID: in.RuntimeID,
				Name:      in.Name,
			},
		); err != nil {
			return err
		}
		row, readErr := q.GetDestinationByKey(
			ctx,
			dbsqlc.GetDestinationByKeyParams{AdapterID: in.AdapterID, LocalKey: in.Key},
		)
		if readErr != nil {
			return readErr
		}
		view, readErr := q.GetDestination(ctx, dbsqlc.GetDestinationParams{ID: row.ID})
		if readErr != nil {
			return readErr
		}
		destination, readErr = destinationFromRow(view)
		return readErr
	})
	return destination, err
}

func (r *Repository) GetDestination(
	ctx context.Context,
	id notifications.DestinationID,
) (notifications.Destination, error) {
	if err := notifications.ValidateID(string(id), "ndst_"); err != nil {
		return notifications.Destination{}, err
	}
	row, err := r.queries.GetDestination(ctx, dbsqlc.GetDestinationParams{ID: string(id)})
	if errors.Is(err, sql.ErrNoRows) {
		return notifications.Destination{}, notifications.ErrDestinationNotFound
	}
	if err != nil {
		return notifications.Destination{}, err
	}
	return destinationFromRow(row)
}

func (r *Repository) Admit(
	ctx context.Context,
	in notifications.SendInput,
	start, deadline time.Time,
) (notifications.Attempt, bool, error) {
	if err := notifications.ValidateSend(in); err != nil {
		return notifications.Attempt{}, false, err
	}
	if start.IsZero() || !deadline.Equal(start.Add(notifications.SendTimeout)) {
		return notifications.Attempt{}, false, errors.New("notification start time and send deadline are required")
	}
	var attempt notifications.Attempt
	var available bool
	err := r.transaction(ctx, func(q *dbsqlc.Queries, _ *attemptCompletions) error {
		row, err := q.GetDestination(ctx, dbsqlc.GetDestinationParams{ID: string(in.DestinationID)})
		if errors.Is(err, sql.ErrNoRows) {
			return notifications.ErrDestinationNotFound
		}
		if err != nil {
			return err
		}
		destination, err := destinationFromRow(row)
		if err != nil {
			return err
		}
		route, err := destinationRouteFromRow(row)
		if err != nil {
			return err
		}
		attempt = notifications.Attempt{
			ID:              in.AttemptID,
			DestinationID:   in.DestinationID,
			DestinationName: destination.Name,
			Route:           route,
			Message:         in.Message,
			StartedAt:       start.UTC(),
			Deadline:        deadline.UTC(),
		}
		available = destination.Available
		return q.InsertAttempt(
			ctx,
			dbsqlc.InsertAttemptParams{
				ID:              string(in.AttemptID),
				DestinationID:   row.ID,
				DestinationName: row.Name,
				AdapterID:       row.AdapterID,
				LocalKey:        row.LocalKey,
				RuntimeID:       row.RuntimeID,
				Title:           in.Message.Title,
				Message:         in.Message.Text,
				StartedAt:       timestamp(start),
				Deadline:        timestamp(deadline),
			},
		)
	})
	// A reserved identity is not a deduplication key. Distinguish a collision
	// from ambiguous storage failure so consumers cannot adopt a prior attempt.
	type sqliteError interface{ Code() int }
	var databaseError sqliteError
	if errors.As(err, &databaseError) && databaseError.Code() == 1555 {
		return notifications.Attempt{}, false, notifications.ErrAttemptIDConflict
	}
	return attempt, available, err
}

func (r *Repository) Complete(
	ctx context.Context,
	id notifications.AttemptID,
	e notifications.Evidence,
	completed time.Time,
) (notifications.Attempt, error) {
	if notifications.ValidateID(string(id), "ntf_") != nil || notifications.ValidateEvidence(e) != nil {
		return notifications.Attempt{}, notifications.ErrInvalidInput
	}
	if completed.IsZero() {
		return notifications.Attempt{}, errors.New("notification completion time is required")
	}
	var attempt notifications.Attempt
	err := r.transaction(ctx, func(q *dbsqlc.Queries, completions *attemptCompletions) error {
		rows, err := q.CompleteAttempt(
			ctx,
			dbsqlc.CompleteAttemptParams{
				ID:          string(id),
				Outcome:     string(e.Outcome),
				ReasonCode:  e.ReasonCode,
				Receipt:     e.Receipt,
				CompletedAt: sql.NullString{String: timestamp(completed), Valid: true},
			},
		)
		if err != nil {
			return err
		}
		row, err := q.GetAttempt(ctx, dbsqlc.GetAttemptParams{ID: string(id)})
		if errors.Is(err, sql.ErrNoRows) {
			return notifications.ErrAttemptNotFound
		}
		if err != nil {
			return err
		}
		attempt, err = attemptFromRow(row)
		if err != nil {
			return err
		}
		if rows == 0 && (attempt.Outcome != e.Outcome || attempt.ReasonCode != e.ReasonCode ||
			attempt.Receipt != e.Receipt || attempt.CompletedAt == nil || !attempt.CompletedAt.Equal(completed)) {
			attempt = notifications.Attempt{}
			return notifications.ErrCompletionConflict
		}
		if rows == 1 {
			completions.Add(attempt)
		}
		return err
	})
	return attempt, err
}
func (r *Repository) GetAttempt(ctx context.Context, id notifications.AttemptID) (notifications.Attempt, error) {
	if err := notifications.ValidateID(string(id), "ntf_"); err != nil {
		return notifications.Attempt{}, err
	}
	row, err := r.queries.GetAttempt(ctx, dbsqlc.GetAttemptParams{ID: string(id)})
	if errors.Is(err, sql.ErrNoRows) {
		return notifications.Attempt{}, notifications.ErrAttemptNotFound
	}
	if err != nil {
		return notifications.Attempt{}, err
	}
	return attemptFromRow(row)
}
func (r *Repository) Recover(ctx context.Context, at time.Time) error {
	if at.IsZero() {
		return errors.New("notification recovery time is required")
	}
	return r.transaction(ctx, func(q *dbsqlc.Queries, completions *attemptCompletions) error {
		rows, err := q.RecoverAttempts(
			ctx,
			dbsqlc.RecoverAttemptsParams{CompletedAt: sql.NullString{String: timestamp(at), Valid: true}},
		)
		if err != nil {
			return err
		}
		for _, row := range rows {
			attempt, mapErr := attemptFromRow(row)
			if mapErr != nil {
				// Reporting is best-effort: the interruption writes commit
				// regardless, so a corrupt retained row cannot block startup.
				completions.Skip(telemetry.Skipped{
					Event: "notification.attempt_completed",
					Attrs: []slog.Attr{slog.String("attempt_id", row.ID)},
				})
				continue
			}
			completions.Add(attempt)
		}
		return nil
	})
}
func (r *Repository) DeleteHistoryBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	if limit < 1 || limit > 500 {
		return 0, notifications.ErrInvalidInput
	}
	if cutoff.IsZero() {
		return 0, errors.New("notification retention cutoff is required")
	}
	return r.queries.DeleteHistoryBefore(
		ctx,
		dbsqlc.DeleteHistoryBeforeParams{
			CompletedAt: sql.NullString{String: timestamp(cutoff), Valid: true},
			Limit:       int64(limit),
		},
	)
}

type cursor struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Time    string `json:"time"`
	Filter  string `json:"filter"`
}

func encodeCursor(c cursor) string {
	c.Version = 1
	payload, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(payload)
}
func decodeCursor(value, kind, filter string) (cursor, error) {
	if value == "" {
		return cursor{}, nil
	}
	var c cursor
	const maximumCursorSize = 2048
	if len(value) > maximumCursorSize {
		return c, notifications.ErrInvalidInput
	}
	payload, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil {
		return c, notifications.ErrInvalidInput
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&c) != nil || decoder.Decode(&struct{}{}) != io.EOF || c.Version != 1 || c.Kind != kind ||
		c.Filter != filter {
		return c, notifications.ErrInvalidInput
	}
	prefix := "ndst_"
	if kind == "attempt" {
		prefix = "ntf_"
		at, parseErr := time.Parse(time.RFC3339Nano, c.Time)
		if parseErr != nil || c.Time != timestamp(at) {
			return c, notifications.ErrInvalidInput
		}
	} else if c.Time != "" {
		return c, notifications.ErrInvalidInput
	}
	if err = notifications.ValidateID(c.ID, prefix); err != nil {
		return c, err
	}
	return c, nil
}

func (r *Repository) ListDestinations(
	ctx context.Context,
	limit int,
	value string,
) (notifications.DestinationPage, error) {
	page := notifications.DestinationPage{Items: []notifications.Destination{}}
	limit, err := notifications.PageLimit(limit)
	if err != nil {
		return page, err
	}
	c, err := decodeCursor(value, "destination", "")
	if err != nil {
		return page, err
	}
	rows, err := r.queries.ListDestinations(ctx, dbsqlc.ListDestinationsParams{ID: c.ID, Limit: int64(limit + 1)})
	if err != nil {
		return page, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		page.NextCursor = encodeCursor(cursor{Kind: "destination", ID: rows[limit-1].ID})
	}
	for _, row := range rows {
		destination, mapErr := destinationFromRow(dbsqlc.GetDestinationRow(row))
		if mapErr != nil {
			return notifications.DestinationPage{}, mapErr
		}
		page.Items = append(page.Items, destination)
	}
	return page, nil
}

func (r *Repository) ListAttempts(
	ctx context.Context,
	f notifications.AttemptFilter,
) (notifications.AttemptPage, error) {
	page := notifications.AttemptPage{Items: []notifications.Attempt{}}
	limit, err := notifications.PageLimit(f.Limit)
	if err != nil {
		return page, err
	}
	if f.DestinationID != "" {
		if err = notifications.ValidateID(string(f.DestinationID), "ndst_"); err != nil {
			return page, err
		}
	}
	c, err := decodeCursor(f.Cursor, "attempt", string(f.DestinationID))
	if err != nil {
		return page, err
	}
	rows, err := r.queries.ListAttempts(
		ctx,
		dbsqlc.ListAttemptsParams{
			DestinationID: string(f.DestinationID),
			BeforeTime:    c.Time,
			BeforeID:      c.ID,
			PageLimit:     int64(limit + 1),
		},
	)
	if err != nil {
		return page, fmt.Errorf("list notification attempts: %w", err)
	}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		page.NextCursor = encodeCursor(
			cursor{Kind: "attempt", ID: last.ID, Time: last.StartedAt, Filter: string(f.DestinationID)},
		)
	}
	for _, row := range rows {
		a, mapErr := attemptFromRow(row)
		if mapErr != nil {
			return page, mapErr
		}
		page.Items = append(page.Items, a)
	}
	return page, nil
}
