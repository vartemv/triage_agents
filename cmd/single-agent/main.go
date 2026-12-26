package main

import (
	"context"
	"log"
	"os"
	"time"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
)

const (
	agentName           = "single"
	pubsubComponentName = "incidentspubsub"
	latencyLogTopic     = "latencylog"
)

func main() {
	pc, err := llm.NewPromptCreator()
	if err != nil {
		log.Fatal(err)
	}
	client := llm.NewClient()

	dClient, err := dapr.NewClient()
	if err != nil {
		log.Printf("[%s] no dapr sidecar available, latency events will not be published: %v", agentName, err)
		dClient = nil
	} else {
		defer dClient.Close()
	}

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

		publishLatencyEvent(ctx, dClient, model.IncidentQueuedEvent{IncidentID: incident.IncidentID, Timestamp: time.Now()})

		data := model.ParseIncident(incident)

		prompt, err := pc.Build(agentName, data)
		if err != nil {
			log.Printf("[%s] incident=%s failed to build prompt: %v", agentName, incident.IncidentID, err)
			continue
		}
		log.Printf("[%s] incident=%s prompt sent to LLM:\n%s", agentName, incident.IncidentID, prompt)

		response, err := client.QueryModel(ctx, prompt, agentName, incident.IncidentID)
		if err != nil {
			log.Printf("[%s] incident=%s LLM query failed: %v", agentName, incident.IncidentID, err)
			continue
		}
		log.Printf("[%s] incident=%s LLM response:\n%s", agentName, incident.IncidentID, response)

		publishLatencyEvent(ctx, dClient, model.IncidentCompletedEvent{
			IncidentID: incident.IncidentID,
			Decision:   model.ExtractDecision(response),
			Timestamp:  time.Now(),
		})
	}
}

func publishLatencyEvent(ctx context.Context, dClient dapr.Client, event any) {
	if dClient == nil {
		return
	}
	if err := dClient.PublishEvent(ctx, pubsubComponentName, latencyLogTopic, event); err != nil {
		log.Printf("[%s] failed to publish latency event: %v", agentName, err)
	}
}
