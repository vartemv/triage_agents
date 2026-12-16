package agents

import (
	"context"
	"errors"

	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/model"
)

type EvidenceAgent struct {
	Name          string
	PromptCreator *llm.PromptCreator
	Client        *llm.LLMClient
}

func NewEvidenceAgent(name string, pc *llm.PromptCreator, c *llm.LLMClient) *EvidenceAgent {
	return &EvidenceAgent{
		Name:          name,
		PromptCreator: pc,
		Client:        c,
	}
}

func (ea *EvidenceAgent) Analyze(ctx context.Context, incident model.Incident) (model.Report, error) {
	select {
	case <-ctx.Done():
		return model.Report{Summary: "Timeout"}, errors.New("Context done, didnt get answer from the model")
	default:
		parsedIncident := model.ParseIncident(incident)
		prompt, err := ea.PromptCreator.Build(ea.Name, parsedIncident)
		if err != nil {
			return model.Report{Summary: "Failed to build prompt"}, err
		}

		response, err := ea.Client.QueryModel(ctx, prompt, ea.Name)

		if err != nil {
			return model.Report{Summary: "Query problem"}, err
		}

		return model.Report{Summary: response}, nil
	}
}

