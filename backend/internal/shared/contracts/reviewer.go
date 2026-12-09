package contracts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ReviewerContact holds the identity and work email of a reviewer/worker resolved from the database.
type ReviewerContact struct {
	UserID uuid.UUID
	Name   string
	Email  string
}

// ReviewerQueuePort defines the reviewer assignment operations exposed by auth_identity.
type ReviewerQueuePort interface {
	// PickAvailableReviewer selects the least-loaded available reviewer holding one of allowedRoles within tx.
	PickAvailableReviewer(ctx context.Context, tx pgx.Tx, allowedRoles []string, excludeUserIDs []uuid.UUID) (*uuid.UUID, error)
	// ResolveNotificationRecipients returns the assigned worker (if set and active with email) or all active workers matching allowedRoles.
	ResolveNotificationRecipients(ctx context.Context, assignedReviewerID *uuid.UUID, allowedRoles []string, excludeUserIDs []uuid.UUID) ([]ReviewerContact, error)
}

// ReportQueueDispatcher dispatches queued unassigned reports when reviewer capacity frees up.
type ReportQueueDispatcher interface {
	// DispatchQueuedReports assigns open unassigned investigations to available reviewers and returns the count assigned.
	DispatchQueuedReports(ctx context.Context) (int, error)
}
