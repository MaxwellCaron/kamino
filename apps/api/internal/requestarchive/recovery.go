// Package requestarchive settles tasks accepted before the request queue was retired.
package requestarchive

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/audit"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type taskReader interface {
	GetTaskStatus(context.Context, string, string) (*proxmox.TaskStatus, error)
}

type archive struct {
	db    *pgxpool.Pool
	px    taskReader
	audit *audit.Service
}

// Reconcile only observes recorded tasks. Once no observable task remains it exits.
func Reconcile(ctx context.Context, db *pgxpool.Pool, px taskReader, auditService *audit.Service) {
	s := archive{db, px, auditService}
	for {
		retry, err := s.reconcile(ctx)
		if err != nil {
			log.Printf("Reconcile archived requests: %v", err)
		} else if !retry {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func (s *archive) recordExecutionOutcome(
	ctx context.Context,
	id uuid.UUID,
	kind string,
	inventoryItemID *uuid.UUID,
	previous database.RequestStatus,
	result error,
) error {
	status := database.RequestStatusExecuted
	auditStatus := "succeeded"
	var message *string
	if result != nil {
		status = database.RequestStatusExecutionFailed
		auditStatus = "failed"
		if errors.Is(result, proxmox.ErrOutcomeUnconfirmed) {
			status = database.RequestStatusOutcomeUnconfirmed
			auditStatus = "started"
		}
		detail := result.Error()
		message = &detail
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	_, err = q.SetRequestOutcome(ctx, database.SetRequestOutcomeParams{
		ID:             id,
		PreviousStatus: previous,
		Outcome:        status,
		ErrorMessage:   message,
	})
	if err != nil {
		return err
	}
	_, err = q.CreateRequestEvent(ctx, database.CreateRequestEventParams{
		RequestID:    id,
		EventKind:    database.RequestEventKind(status),
		FromStatus:   database.NullRequestStatus{RequestStatus: previous, Valid: true},
		ToStatus:     status,
		ErrorMessage: message,
	})
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	s.audit.Record(ctx, audit.EventParams{
		ActionKind:      "request." + string(status),
		TargetKind:      "request",
		InventoryItemID: inventoryItemID,
		Status:          auditStatus,
		ErrorMessage:    message,
		Metadata:        map[string]any{"request_id": id.String(), "request_kind": kind},
	})
	return nil
}

func (s *archive) reconcile(ctx context.Context) (bool, error) {
	rows, err := database.New(s.db).ListRequestExecutionsForRecovery(ctx)
	if err != nil {
		return false, err
	}
	var retry bool
	var failures []error
	for _, row := range rows {
		result := s.observeInterruptedTask(ctx, row.TaskNode, row.TaskUpid)
		if errors.Is(result, proxmox.ErrOutcomeUnconfirmed) {
			if row.TaskUpid != nil && row.TaskNode != nil {
				retry = true
			}
			if row.Status == database.RequestStatusOutcomeUnconfirmed {
				continue
			}
		}
		err := s.recordExecutionOutcome(ctx, row.ID, row.Kind, row.InventoryItemID, row.Status, result)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			failures = append(failures, fmt.Errorf("settle request %s: %w", row.ID, err))
		}
	}
	return retry, errors.Join(failures...)
}

func (s *archive) observeInterruptedTask(ctx context.Context, node, upid *string) error {
	if node == nil || upid == nil {
		return fmt.Errorf("%w: no task was recorded", proxmox.ErrOutcomeUnconfirmed)
	}
	status, err := s.px.GetTaskStatus(ctx, *node, *upid)
	if err != nil {
		return fmt.Errorf("%w: could not read task %s on %s", proxmox.ErrOutcomeUnconfirmed, *upid, *node)
	}
	if done, err := status.Finished(); done {
		return err
	}
	return fmt.Errorf("%w: task %s on %s has no final result", proxmox.ErrOutcomeUnconfirmed, *upid, *node)
}
