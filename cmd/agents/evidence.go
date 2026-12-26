package agents

import (
	"context"
	"errors"
	"log"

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
		log.Printf("[%s] Analyze incident=%s aborted: context done before starting", ea.Name, incident.IncidentID)
		return model.Report{Summary: "Timeout"}, errors.New("Context done, didnt get answer from the model")
	default:
		log.Printf("[%s] Analyze incident=%s input=%+v", ea.Name, incident.IncidentID, incident)

		parsedIncident := model.ParseIncident(incident)
		log.Printf("[%s] incident=%s parsed=%+v", ea.Name, incident.IncidentID, parsedIncident)

		prompt, err := ea.PromptCreator.Build(ea.Name, parsedIncident)
		if err != nil {
			log.Printf("[%s] incident=%s failed to build prompt: %v", ea.Name, incident.IncidentID, err)
			return model.Report{Summary: "Failed to build prompt"}, err
		}
		log.Printf("[%s] incident=%s prompt sent to LLM:\n%s", ea.Name, incident.IncidentID, prompt)

		response, err := ea.Client.QueryModel(ctx, prompt, ea.Name, incident.IncidentID)
		if err != nil {
			log.Printf("[%s] incident=%s LLM query failed: %v", ea.Name, incident.IncidentID, err)
			return model.Report{Summary: "Query problem"}, err
		}
		log.Printf("[%s] incident=%s LLM response:\n%s", ea.Name, incident.IncidentID, response)

		return model.Report{Summary: response}, nil
	}
}
