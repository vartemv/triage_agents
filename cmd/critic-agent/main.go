package main

import (
	"context"
	"encoding/json"
	"log"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/dapr/go-sdk/service/common"
	"github.com/vartemv/triage-agents/cmd/agents"

	spec "github.com/vartemv/triage-agents/internal/agents"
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
	dClient, err := dapr.NewClient()
	if err != nil {
		log.Fatal(err)
	}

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
		agents.Subscription{Sub: expectedSetSub, Handler: NewExpectedSetHandler(criticAgent, completeStore, cacheStore, reportStore)},
	)
	if err != nil {
		log.Fatal(err)
		return
	}
}

func NewExpectedSetHandler(agent spec.Agent, completeStore store.CompletenessStore, cacheStore store.CacheStore, stateStore store.ReportStore) func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
	return func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
		var expected model.ExpectedSet
		if err := json.Unmarshal(e.Data.([]byte), &expected); err != nil {
			return false, err
		}

		if nowComplete, processed, err := completeStore.SetExpected(ctx, expected.Incident.IncidentID, expected.Set); err != nil {
			return true, err
		} else if nowComplete && !processed {
			if _, err := agents.AnalyzeAndRecord(ctx, agent, agentName, expected.Incident, cacheStore, stateStore); err != nil {
				return true, err
			}
			err = completeStore.MarkProcessed(ctx, expected.Incident.IncidentID)
			if err != nil {
				return true, err
			}
		}
		return false, nil
	}
}

func NewIncidentHandler(agent spec.Agent, dClient dapr.Client, agentName string, completeStore store.CompletenessStore,
	cacheStore store.CacheStore, stateStore store.ReportStore) func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
	return func(ctx context.Context, e *common.TopicEvent) (retry bool, err error) {
		var finding model.FindingEvent
		if err := json.Unmarshal(e.Data.([]byte), &finding); err != nil {
			return false, err
		}

		if nowComplete, processed, err := completeStore.AddFinding(ctx, finding.Incident.IncidentID, finding.AgentName); err != nil {
			return true, err
		} else if nowComplete && !processed {
			if _, err := agents.AnalyzeAndRecord(ctx, agent, agentName, finding.Incident, cacheStore, stateStore); err != nil {
				return true, err
			}
			err = completeStore.MarkProcessed(ctx, finding.Incident.IncidentID)
			if err != nil {
				return true, err
			}
		}
		return false, nil
	}

}
