package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ReviewerQueuePort defines the reviewer assignment operations exposed by auth_identity.
type ReviewerQueuePort interface {
	// PickAvailableReviewer selects the least-loaded available reviewer holding one of allowedRoles within tx.
	PickAvailableReviewer(ctx context.Context, tx pgx.Tx, allowedRoles []string, excludeUserIDs []uuid.UUID) (*uuid.UUID, error)
}

// ReportQueueDispatcher dispatches queued unassigned reports when reviewer capacity frees up.
type ReportQueueDispatcher interface {
	// DispatchQueuedReports assigns open unassigned investigations to available reviewers and returns the count assigned.
	DispatchQueuedReports(ctx context.Context) (int, error)
}
