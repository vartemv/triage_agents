package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/vartemv/triage-agents/internal/daprutil"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
)

const (
	pubsubComponentName    = "incidentspubsub"
	pubsubIncidentTopic    = "incidents"
	pubsubExpectedSetTopic = "expectedset"
	latencyLogTopic        = "latencylog"
)

const sequentialDelay = 15 * time.Second

func main() {
	client := daprutil.MustNewClient()
	defer client.Close()

	sequential, _ := strconv.ParseBool(os.Getenv("SEQUENTIAL"))
	if sequential {
		log.Printf("[choreography] sequential mode enabled: sleeping %s between incidents", sequentialDelay)
	}

	// Idempotency experiment: publish each incident's event N times back-to-back
	// instead of once, so evidence-agent/threatintel-agent genuinely race on the
	// same incident ID rather than relying on a timed-out/killed delivery.
	duplicateCount, err := strconv.Atoi(os.Getenv("DUPLICATE_PUBLISH_COUNT"))
	if err != nil || duplicateCount < 1 {
		duplicateCount = 1
	}
	if duplicateCount > 1 {
		log.Printf("[choreography] duplicate-publish mode enabled: publishing each incident %d times", duplicateCount)
	}

	dl := dataloader.NewDirJSONLoader(os.DirFS("."), "data/bundles/incidents")
	incidents, err := dl.Load(context.Background())
	if err != nil {
		log.Fatalf("failed to load incidents: %v", err)
	}
	if len(incidents) == 0 {
		log.Fatal("no incidents found in data/bundles/incidents")
	}

	// Load experiment: publish loadCount incidents (cycling through the real
	// fixtures under a dedicated ID namespace) instead of the fixed 25, so
	// concurrency can be swept independently of the dataset size.
	if loadCount, _ := strconv.Atoi(os.Getenv("LOAD_INCIDENT_COUNT")); loadCount > 0 {
		log.Printf("[choreography] load mode enabled: publishing %d incidents", loadCount)
		incidents = model.BuildLoadBatch(incidents, loadCount)
	}

	for _, incident := range incidents {
		queuedEvent := model.IncidentQueuedEvent{IncidentID: incident.IncidentID, Timestamp: time.Now()}
		if err := client.PublishEvent(context.Background(), pubsubComponentName, latencyLogTopic, queuedEvent); err != nil {
			log.Printf("[choreography] failed to publish queued event incident=%s: %v", incident.IncidentID, err)
		}

		for i := 1; i <= duplicateCount; i++ {
			log.Printf("[choreography] publishing incident=%s to topic=%s (copy %d/%d)", incident.IncidentID, pubsubIncidentTopic, i, duplicateCount)
			if err := client.PublishEvent(context.Background(), pubsubComponentName, pubsubIncidentTopic, model.ToPBIncident(incident)); err != nil {
				log.Printf("[choreography] failed to publish incident=%s: %v", incident.IncidentID, err)
				panic(err)
			}
		}

		expected := model.ExpectedSet{Incident: incident, Set: []string{"evidence-agent", "threatintel-agent"}}
		log.Printf("[choreography] publishing expectedSet incident=%s set=%v to topic=%s", incident.IncidentID, expected.Set, pubsubExpectedSetTopic)
		err = client.PublishEvent(context.Background(), pubsubComponentName, pubsubExpectedSetTopic, expected)
		if err != nil {
			log.Printf("[choreography] failed to publish expectedSet incident=%s: %v", incident.IncidentID, err)
			panic(err)
		}

		fmt.Println("Published data:", incident.IncidentID)

		if sequential {
			time.Sleep(sequentialDelay)
		}
	}
}
