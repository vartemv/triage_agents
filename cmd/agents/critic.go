package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/store"
)

type CriticAgent struct {
	Name          string
	PromptCreator *llm.PromptCreator
	Client        *llm.LLMClient
	Store         store.ReportStore
}

func NewCriticAgent(name string, pc *llm.PromptCreator, c *llm.LLMClient, store store.ReportStore) *CriticAgent {
	return &CriticAgent{
		Name:          name,
		PromptCreator: pc,
		Client:        c,
		Store:         store,
	}
}

type criticInput struct {
	model.ParsedIncident
	Findings map[string]model.Report `json:"findings"`
}

func (ca *CriticAgent) Analyze(ctx context.Context, incident model.Incident) (model.Report, error) {
	select {
	case <-ctx.Done():
		return model.Report{Summary: "Timeout"}, errors.New("context done, didnt get answer from the model")
	default:
		parsedIncident := model.ParseIncident(incident)

		findings, err := ca.Store.GetReports(ctx, incident.IncidentID)
		if err != nil {
			return model.Report{Summary: "Failed to load findings"}, err
		}

		for key, value := range findings {
			fmt.Printf("Seeing %s : %v\n", key, value)
		}

		data := criticInput{
			ParsedIncident: parsedIncident,
			Findings:       findings,
		}

		prompt, err := ca.PromptCreator.Build(ca.Name, data)
		fmt.Printf("%v\n", prompt)
		if err != nil {
			return model.Report{Summary: "Failed to build prompt"}, err
		}

		response, err := ca.Client.QueryModel(ctx, prompt, ca.Name)
		if err != nil {
			return model.Report{Summary: "Query problem"}, err
		}

		return model.Report{Summary: response}, nil
	}
}
