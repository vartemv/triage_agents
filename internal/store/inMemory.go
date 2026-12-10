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
}

type InMemoryStore struct {
	memory map[string][]model.Report
}

func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{memory: make(map[string][]model.Report)}
}

func (m *InMemoryStore) GetReports(ctx context.Context, incidentID string) ([]model.Report, error) {
	return m.memory[incidentID], nil
}

func (m *InMemoryStore) AddReports(incidentID string, report model.Report) error {
	if _, ok := m.memory[incidentID]; ok {
		m.memory[incidentID] = append(m.memory[incidentID], report)
	} else {
		m.memory[incidentID] = []model.Report{report}
	}
	return nil
}
