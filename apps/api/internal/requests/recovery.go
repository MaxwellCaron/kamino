package requests

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/MaxwellCaron/kamino/database"
	"github.com/MaxwellCaron/kamino/internal/proxmox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Service) recordExecutionOutcome(
	ctx context.Context,
	id, requester uuid.UUID,
	kind string,
	inventoryItemID, actor *uuid.UUID,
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
		RequestID:        id,
		EventKind:        database.RequestEventKind(status),
		ActorPrincipalID: actor,
		FromStatus:       validRequestStatus(previous),
		ToStatus:         status,
		ErrorMessage:     message,
	})
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	s.recordAuditEvent(ctx, actor, "request."+string(status), inventoryItemID, auditStatus, message, map[string]any{
		"request_id":   id.String(),
		"request_kind": kind,
	})
	s.notify(ctx, nil, requestChangedEvent(id, requester, kind))
	return nil
}

// RecoverInterruptedRequests settles only executions without a live owner in
// this single-replica API. Reuse the same scan on startup and between approvals.
func (s *Service) RecoverInterruptedRequests(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := database.New(s.db).ListRequestExecutionsForRecovery(ctx)
	if err != nil {
		return nil, err
	}
	var settled []uuid.UUID
	var failures []error
	for _, row := range rows {
		if _, live := s.activeExecutions.Load(row.ID); live {
			continue
		}
		result := s.observeInterruptedTask(ctx, row.TaskNode, row.TaskUpid)
		if row.Status == database.RequestStatusOutcomeUnconfirmed && errors.Is(result, proxmox.ErrOutcomeUnconfirmed) {
			continue
		}
		err := s.recordExecutionOutcome(ctx, row.ID, row.RequesterPrincipalID, row.Kind, row.InventoryItemID, nil, row.Status, result)
		if err == nil {
			settled = append(settled, row.ID)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			failures = append(failures, fmt.Errorf("settle request %s: %w", row.ID, err))
		}
	}
	return settled, errors.Join(failures...)
}

func (s *Service) observeInterruptedTask(ctx context.Context, node, upid *string) error {
	if node == nil || upid == nil {
		return fmt.Errorf("%w: no task was recorded. Check the resource before retrying", proxmox.ErrOutcomeUnconfirmed)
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

func (s *Service) WatchInterruptedRequests(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.RecoverInterruptedRequests(ctx); err != nil {
				log.Printf("Checking interrupted request tasks: %v", err)
			}
		}
	}
}
