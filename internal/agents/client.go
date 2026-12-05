package agents

import (
	"context"

	"github.com/vartemv/triage-agents/internal/model"
)

type Agent interface {
	Analyze(ctx context.Context, incident model.Incident) (model.Report, error)
}
