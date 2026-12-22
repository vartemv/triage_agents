package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
)

const (
	pubsubComponentName    = "incidentspubsub"
	pubsubIncidentTopic    = "incidents"
	pubsubExpectedSetTopic = "expectedset"
)

func main() {
	// Create a new client for Dapr using the SDK
	client, err := dapr.NewClient()
	if err != nil {
		panic(err)
	}
	defer client.Close()

	dl := dataloader.NewDirJSONLoader(os.DirFS("."), "data/bundles/incidents")
	incidents, err := dl.Load(context.Background())
	if err != nil {
		log.Fatalf("failed to load incidents: %v", err)
	}
	if len(incidents) == 0 {
		log.Fatal("no incidents found in data/bundles/incidents")
	}

	for _, incident := range incidents {
		log.Printf("[choreography] publishing incident=%s to topic=%s", incident.IncidentID, pubsubIncidentTopic)
		err := client.PublishEvent(context.Background(), pubsubComponentName, pubsubIncidentTopic, model.ToPBIncident(incident))
		if err != nil {
			log.Printf("[choreography] failed to publish incident=%s: %v", incident.IncidentID, err)
			panic(err)
		}

		expected := model.ExpectedSet{Incident: incident, Set: []string{"evidence-agent", "threatintel-agent"}}
		log.Printf("[choreography] publishing expectedSet incident=%s set=%v to topic=%s", incident.IncidentID, expected.Set, pubsubExpectedSetTopic)
		err = client.PublishEvent(context.Background(), pubsubComponentName, pubsubExpectedSetTopic, expected)
		if err != nil {
			log.Printf("[choreography] failed to publish expectedSet incident=%s: %v", incident.IncidentID, err)
			panic(err)
		}

		fmt.Println("Published data:", incident.IncidentID)

		time.Sleep(10 * time.Second)
	}
}
