package store

import (
	"context"
	"sync"

	"github.com/vartemv/triage-agents/internal/model"
)

type InMemoryStore struct {
	mu     sync.Mutex
	memory map[string]map[string]model.Report
}

func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{memory: make(map[string]map[string]model.Report)}
}

func (m *InMemoryStore) GetReports(ctx context.Context, incidentID string) (map[string]model.Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.memory[incidentID], nil
}

func (m *InMemoryStore) AddReports(ctx context.Context, incidentID string, agent string, report model.Report) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.memory[incidentID] == nil {
		m.memory[incidentID] = make(map[string]model.Report)
	}
	m.memory[incidentID][agent] = report
	return nil
}
