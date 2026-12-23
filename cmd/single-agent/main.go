package main

import (
	"context"
	"log"
	"os"

	"github.com/vartemv/triage-agents/cmd/agents"
	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
)

const agentName = "single"

// singleAgentInput feeds the one consolidated prompt everything the decomposed
// pipeline would have split across evidence-agent and threat-intel-agent, so
// this baseline produces the same kind of final decision the critic does,
// using a single LLM call per incident instead of three.
type singleAgentInput struct {
	model.ParsedIncident
	ThreatIntel string `json:"threat_intel"`
}

func main() {
	pc, err := llm.NewPromptCreator()
	if err != nil {
		log.Fatal(err)
	}
	client := llm.NewClient()

	blocklistLoader := dataloader.NewDirCSVLoader(os.DirFS("."), "data/reputation/ipblocklist_aggressive.csv")
	snapshot, err := blocklistLoader.Load(context.Background())
	if err != nil {
		log.Fatalf("failed to load blocklist snapshot: %v", err)
	}
	// Reused as-is: this never calls the LLM, so it doesn't add to the
	// per-incident LLM call count we're trying to keep at one.
	threatIntel := agents.NewThreatIntelAgent("threat-intel", snapshot)

	incidentLoader := dataloader.NewDirJSONLoader(os.DirFS("."), "data/bundles/incidents")
	incidents, err := incidentLoader.Load(context.Background())
	if err != nil {
		log.Fatalf("failed to load incidents: %v", err)
	}
	if len(incidents) == 0 {
		log.Fatal("no incidents found in data/bundles/incidents")
	}

	ctx := context.Background()
	for _, incident := range incidents {
		log.Printf("[%s] incident=%s starting analysis", agentName, incident.IncidentID)

		tiReport, err := threatIntel.Analyze(ctx, incident)
		if err != nil {
			log.Printf("[%s] incident=%s threat-intel check failed: %v", agentName, incident.IncidentID, err)
			continue
		}

		data := singleAgentInput{
			ParsedIncident: model.ParseIncident(incident),
			ThreatIntel:    tiReport.Summary,
		}

		prompt, err := pc.Build(agentName, data)
		if err != nil {
			log.Printf("[%s] incident=%s failed to build prompt: %v", agentName, incident.IncidentID, err)
			continue
		}
		log.Printf("[%s] incident=%s prompt sent to LLM:\n%s", agentName, incident.IncidentID, prompt)

		response, err := client.QueryModel(ctx, prompt, agentName)
		if err != nil {
			log.Printf("[%s] incident=%s LLM query failed: %v", agentName, incident.IncidentID, err)
			continue
		}
		log.Printf("[%s] incident=%s LLM response:\n%s", agentName, incident.IncidentID, response)
	}
}
