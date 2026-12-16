package store

import (
	"context"

	"github.com/vartemv/triage-agents/internal/model"
)

// ReportStore retrieves the findings other agents have produced for an incident.
// Implementations may back this with an in-memory map, a file, Redis, or
// (later) a Dapr state store.
type ReportStore interface {
	GetReports(ctx context.Context, incidentID string) ([]model.Report, error)
	AddReports(ctx context.Context, incidentID string, report model.Report) error
}
