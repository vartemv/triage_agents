package main

import (
	"context"
	"fmt"
	"log"
	"os"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/dapr/go-sdk/service/common"

	"github.com/vartemv/triage-agents/cmd/agents"
	spec "github.com/vartemv/triage-agents/internal/agents"
	"github.com/vartemv/triage-agents/internal/daprutil"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
	"github.com/vartemv/triage-agents/internal/store"
)

const (
	pubsubComponentName = "incidentspubsub"
	pubsubIncidentTopic = "incidents"
	pubsubFindingsTopic = "findings"
	agentName           = "threatintel-agent"
)

func main() {
	dl := dataloader.NewDirCSVLoader(os.DirFS("."), "data/reputation/ipblocklist_aggressive.csv")
	snapshot, err := dl.Load(context.Background())
	if err != nil {
		log.Fatal(err)
	}

	dClient := daprutil.MustNewClient()

	cacheStore := store.NewCacheDaprStore(dClient, "llmcache")
	reportStore := store.NewDaprStore(dClient, "statestore", 5)
	threatIntelAgent := agents.NewThreatIntelAgent(agentName, snapshot)

	sub := &common.Subscription{
		PubsubName: pubsubComponentName,
		Topic:      pubsubIncidentTopic,
		Route:      "/" + pubsubIncidentTopic,
	}

	err = agents.RegisterAgentServer(threatIntelAgent, agentName, cacheStore, reportStore, dClient,
		agents.Subscription{Sub: sub, Handler: NewIncidentHandler(threatIntelAgent, dClient, agentName, cacheStore, reportStore)})
	if err != nil {
		log.Fatal(err)
		return
	}
}

func NewIncidentHandler(agent spec.Agent, dClient dapr.Client, agentName string, cacheStore store.CacheStore, reportStore store.ReportStore) func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
	return func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
		var incident pb.Incident
		if err := e.Struct(&incident); err != nil {
			log.Printf("[%s] failed to unmarshal incident event: %v", agentName, err)
			return false, err
		}
		log.Printf("[%s] received incident=%s", agentName, incident.IncidentId)

		incidentModel := agents.ToModelIncident(&incident)

		report, err := agents.AnalyzeAndRecord(ctx, agent, agentName, incidentModel, cacheStore, reportStore, dClient, nil)
		if err != nil {
			log.Printf("[%s] AnalyzeAndRecord failed incident=%s: %v", agentName, incident.IncidentId, err)
			return true, err
		}

		finding := model.FindingEvent{
			Incident:  incidentModel,
			AgentName: agentName,
			Report:    report,
		}

		err = dClient.PublishEvent(context.Background(), pubsubComponentName, pubsubFindingsTopic, finding)
		if err != nil {
			log.Printf("[%s] failed to publish finding incident=%s: %v", agentName, incident.IncidentId, err)
			return true, err
		}

		fmt.Println("Published data from threatintel-agent:", incident.IncidentId)
		log.Printf("[%s] published finding incident=%s report=%+v", agentName, incident.IncidentId, report)

		return false, nil
	}

}
