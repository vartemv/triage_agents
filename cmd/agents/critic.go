package agents

import (
	"context"
	"errors"
	"log"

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
		log.Printf("[%s] Analyze incident=%s aborted: context done before starting", ca.Name, incident.IncidentID)
		return model.Report{Summary: "Timeout"}, errors.New("context done, didnt get answer from the model")
	default:
		log.Printf("[%s] Analyze incident=%s input=%+v", ca.Name, incident.IncidentID, incident)
		parsedIncident := model.ParseIncident(incident)

		findings, err := ca.Store.GetReports(ctx, incident.IncidentID)
		if err != nil {
			log.Printf("[%s] incident=%s failed to load findings: %v", ca.Name, incident.IncidentID, err)
			return model.Report{Summary: "Failed to load findings"}, err
		}
		log.Printf("[%s] incident=%s loaded %d finding(s) from ReportStore", ca.Name, incident.IncidentID, len(findings))
		for key, value := range findings {
			log.Printf("[%s] incident=%s finding from=%s report=%+v", ca.Name, incident.IncidentID, key, value)
		}

		data := criticInput{
			ParsedIncident: parsedIncident,
			Findings:       findings,
		}

		prompt, err := ca.PromptCreator.Build(ca.Name, data)
		if err != nil {
			log.Printf("[%s] incident=%s failed to build prompt: %v", ca.Name, incident.IncidentID, err)
			return model.Report{Summary: "Failed to build prompt"}, err
		}
		log.Printf("[%s] incident=%s prompt sent to LLM:\n%s", ca.Name, incident.IncidentID, prompt)

		response, err := ca.Client.QueryModel(ctx, prompt, ca.Name, incident.IncidentID)
		if err != nil {
			log.Printf("[%s] incident=%s LLM query failed: %v", ca.Name, incident.IncidentID, err)
			return model.Report{Summary: "Query problem"}, err
		}
		log.Printf("[%s] incident=%s LLM response:\n%s", ca.Name, incident.IncidentID, response)

		return model.Report{Summary: response}, nil
	}
}
