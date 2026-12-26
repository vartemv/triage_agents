package main

import (
	"context"
	"log"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/dapr/go-sdk/service/common"
	"github.com/vartemv/triage-agents/cmd/agents"

	spec "github.com/vartemv/triage-agents/internal/agents"
	"github.com/vartemv/triage-agents/internal/daprutil"
	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/store"
)

const (
	pubsubComponentName    = "incidentspubsub"
	pubsubFindingsTopic    = "findings"
	pubsubExpectedSetTopic = "expectedset"
	agentName              = "critic-agent"
)

func main() {
	pc, err := llm.NewPromptCreator()
	if err != nil {
		log.Fatal(err)
	}
	client := llm.NewClient()
	dClient := daprutil.MustNewClient()

	reportStore := store.NewDaprStore(dClient, "statestore", 5)
	cacheStore := store.NewCacheDaprStore(dClient, "llmcache")
	completeStore := store.NewDaprCompletenessStore(dClient, "completenessstore", 5)

	criticAgent := agents.NewCriticAgent(agentName, pc, client, reportStore)

	findingsSub := &common.Subscription{
		PubsubName: pubsubComponentName,
		Topic:      pubsubFindingsTopic,
		Route:      "/" + pubsubFindingsTopic,
	}

	expectedSetSub := &common.Subscription{
		PubsubName: pubsubComponentName,
		Topic:      pubsubExpectedSetTopic,
		Route:      "/" + pubsubExpectedSetTopic,
	}

	err = agents.RegisterAgentServer(criticAgent, agentName, cacheStore, reportStore, dClient,
		agents.Subscription{Sub: findingsSub, Handler: NewIncidentHandler(criticAgent, dClient, agentName, completeStore, cacheStore, reportStore)},
		agents.Subscription{Sub: expectedSetSub, Handler: NewExpectedSetHandler(criticAgent, completeStore, cacheStore, reportStore, dClient)},
	)
	if err != nil {
		log.Fatal(err)
		return
	}
}

func NewExpectedSetHandler(agent spec.Agent, completeStore store.CompletenessStore, cacheStore store.CacheStore, stateStore store.ReportStore, dClient dapr.Client) func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
	return func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
		log.Printf("[%s] expected-set raw event bytes: %s", agentName, e.RawData)
		var expected model.ExpectedSet
		if err := e.Struct(&expected); err != nil {
			log.Printf("[%s] failed to unmarshal expected-set event: %v", agentName, err)
			return false, err
		}
		log.Printf("[%s] received expectedSet incident=%s set=%v full=%+v", agentName, expected.Incident.IncidentID, expected.Set, expected)

		if nowComplete, processed, err := completeStore.SetExpected(ctx, expected.Incident.IncidentID, expected.Set); err != nil {
			log.Printf("[%s] SetExpected failed incident=%s: %v", agentName, expected.Incident.IncidentID, err)
			return true, err
		} else if nowComplete && !processed {
			log.Printf("[%s] incident=%s now complete (triggered by expectedset), deciding", agentName, expected.Incident.IncidentID)
			decision, err := agents.AnalyzeAndRecord(ctx, agent, agentName, expected.Incident, cacheStore, stateStore, dClient, expected.Set)
			if err != nil {
				log.Printf("[%s] decision failed incident=%s: %v", agentName, expected.Incident.IncidentID, err)
				return true, err
			}
			log.Printf("[%s] decision=%+v incident=%s", agentName, decision, expected.Incident.IncidentID)
			err = completeStore.MarkProcessed(ctx, expected.Incident.IncidentID)
			if err != nil {
				log.Printf("[%s] MarkProcessed failed incident=%s: %v", agentName, expected.Incident.IncidentID, err)
				return true, err
			}
		} else {
			agents.PublishAuditInput(ctx, dClient, agentName, expected.Incident, expected.Set)
		}
		return false, nil
	}
}

func NewIncidentHandler(agent spec.Agent, dClient dapr.Client, agentName string, completeStore store.CompletenessStore,
	cacheStore store.CacheStore, stateStore store.ReportStore) func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
	return func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
		var finding model.FindingEvent
		if err := e.Struct(&finding); err != nil {
			log.Printf("[%s] failed to unmarshal finding event: %v", agentName, err)
			return false, err
		}
		log.Printf("[%s] received finding incident=%s from=%s report=%+v", agentName, finding.Incident.IncidentID, finding.AgentName, finding.Report)

		if nowComplete, processed, expectedSet, err := completeStore.AddFinding(ctx, finding.Incident.IncidentID, finding.AgentName); err != nil {
			log.Printf("[%s] AddFinding failed incident=%s: %v", agentName, finding.Incident.IncidentID, err)
			return true, err
		} else if nowComplete && !processed {
			log.Printf("[%s] incident=%s now complete (triggered by finding from %s), deciding", agentName, finding.Incident.IncidentID, finding.AgentName)
			decision, err := agents.AnalyzeAndRecord(ctx, agent, agentName, finding.Incident, cacheStore, stateStore, dClient, expectedSet)
			if err != nil {
				log.Printf("[%s] decision failed incident=%s: %v", agentName, finding.Incident.IncidentID, err)
				return true, err
			}
			log.Printf("[%s] decision=%+v incident=%s", agentName, decision, finding.Incident.IncidentID)
			err = completeStore.MarkProcessed(ctx, finding.Incident.IncidentID)
			if err != nil {
				log.Printf("[%s] MarkProcessed failed incident=%s: %v", agentName, finding.Incident.IncidentID, err)
				return true, err
			}
		} else {
			agents.PublishAuditInput(ctx, dClient, agentName, finding.Incident, expectedSet)
		}
		return false, nil
	}

}
