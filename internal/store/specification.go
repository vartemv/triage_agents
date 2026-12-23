package store

import (
	"context"

	"github.com/vartemv/triage-agents/internal/model"
)

// ReportStore retrieves the findings other agents have produced for an incident.
// Implementations may back this with an in-memory map, a file, Redis, or
// (later) a Dapr state store.
type ReportStore interface {
	GetReports(ctx context.Context, incidentID string) (map[string]model.Report, error)
	AddReport(ctx context.Context, incidentID, agent string, report model.Report) error
}
type CacheStore interface {
	GetReport(ctx context.Context, key string) (bool, model.Report, error)
	AddReport(ctx context.Context, key string, report model.Report) error
}

type CompletenessStore interface {
	MarkProcessed(ctx context.Context, incidentID string) error
	AddFinding(ctx context.Context, incidentID, agentName string) (wasComplete, nowComplete bool, expectedSet []string, err error)
	SetExpected(ctx context.Context, incidentID string, expected []string) (wasComplete, nowComplete bool, err error)
}

type CompletenessRecord struct {
	ExpectedSet []string        `json:"expectedSet,omitempty"`
	Findings    map[string]bool `json:"findings"`
	Processed   bool            `json:"processed"`
}
