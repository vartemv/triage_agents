package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/dapr/durabletask-go/workflow"
	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/daprutil"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	sidecar             = "localhost:50001"
	pubsubComponentName = "incidentspubsub"
	latencyLogTopic     = "latencylog"
	sequentialDelay     = 30 * time.Second
)

var agentConn *grpc.ClientConn

func InitAgentConn(target string) error {
	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	agentConn = conn
	return nil
}

func main() {

	r, client := InitRegistry()
	defer client.Close()

	err := InitAgentConn(sidecar)
	if err != nil {
		log.Fatal(err)
		return
	}
	wclient, err := dapr.NewWorkflowClient()
	if err != nil {
		log.Fatal(err)
		return
	}
	fmt.Println("Worker initialized")

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if err = wclient.StartWorker(ctx, r); err != nil {
		log.Fatal(err)
	}
	fmt.Println("runner started")

	dl := dataloader.NewDirJSONLoader(os.DirFS("."), "data/bundles/incidents")
	incidents, err := dl.Load(ctx)
	if err != nil {
		log.Fatalf("failed to load incidents: %v", err)
	}
	if len(incidents) == 0 {
		log.Fatal("no incidents found in data/bundles/incidents")
	}

	// Load experiment: schedule loadCount incidents (cycling through the real
	// fixtures under a dedicated ID namespace) instead of the fixed 25, so
	// concurrency can be swept independently of the dataset size.
	if loadCount, _ := strconv.Atoi(os.Getenv("LOAD_INCIDENT_COUNT")); loadCount > 0 {
		log.Printf("load mode enabled: scheduling %d incidents", loadCount)
		incidents = model.BuildLoadBatch(incidents, loadCount)
	}

	sequential, _ := strconv.ParseBool(os.Getenv("SEQUENTIAL"))
	if sequential {
		log.Printf("sequential mode enabled: sleeping %s between incidents", sequentialDelay)
	}

	// Idempotency experiment: schedule each incident's workflow N times in a
	// row using the same instance ID (the incident ID), instead of once, so
	// it can be observed whether the durable-task engine's own instance-ID
	// uniqueness suppresses the duplicate before it ever reaches AgentActivity,
	// or whether duplicate activity invocations (and duplicate LLM calls)
	// still occur.
	duplicateCount, dcErr := strconv.Atoi(os.Getenv("DUPLICATE_PUBLISH_COUNT"))
	if dcErr != nil || duplicateCount < 1 {
		duplicateCount = 1
	}
	if duplicateCount > 1 {
		log.Printf("duplicate-publish mode enabled: scheduling each incident %d times under distinct workflow instance IDs", duplicateCount)
	}

	instanceIDs := make([]string, 0, len(incidents)*duplicateCount)
	submitWorkers, err := strconv.Atoi(os.Getenv("SUBMIT_WORKERS"))
	if err != nil || submitWorkers < 1 {
		submitWorkers = 64
	}
	if sequential {
		submitWorkers = 1
		log.Printf("sequential mode enabled: submitWorkers=1, sleeping %s between incidents", sequentialDelay)
	} else {
		log.Printf("concurrent submission mode: submitWorkers=%d", submitWorkers)
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, submitWorkers)

	for idx, incident := range incidents {
		incident := incident
		isLast := idx == len(incidents)-1

		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				// Sleep BEFORE releasing the single semaphore slot so the next
				// incident cannot start until the delay finishes.
				if sequential && !isLast {
					time.Sleep(sequentialDelay)
				}
				<-sem
			}()

			input := model.ToPBIncident(incident)

			queuedEvent := model.IncidentQueuedEvent{
				IncidentID: input.IncidentId,
				Timestamp:  time.Now(),
			}
			if err := client.PublishEvent(ctx, pubsubComponentName, latencyLogTopic, queuedEvent); err != nil {
				log.Printf("failed to publish queued event incident=%s: %v", input.IncidentId, err)
			}

			for i := 1; i <= duplicateCount; i++ {
				wfInstanceID := input.IncidentId
				if i > 1 {
					wfInstanceID = fmt.Sprintf("%s-dup%d", input.IncidentId, i)
				}
				id, err := wclient.ScheduleWorkflow(
					ctx,
					"OrchestrationWorkflow",
					workflow.WithInstanceID(wfInstanceID),
					workflow.WithInput(input),
				)
				if err != nil {
					log.Printf("failed to start workflow for incident=%s (copy %d/%d, instance=%s): %v",
						input.IncidentId, i, duplicateCount, wfInstanceID, err)
					continue
				}
				if sequential {
					fmt.Printf("workflow started with id: %v (copy %d/%d)\n", id, i, duplicateCount)
				}
				mu.Lock()
				instanceIDs = append(instanceIDs, id)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	for _, instanceID := range instanceIDs {
		result, err := wclient.WaitForWorkflowCompletion(ctx, instanceID, workflow.WithFetchPayloads(true))
		if err != nil {
			log.Printf("failed to wait for workflow id=%s: %v", instanceID, err)
			continue
		}
		fmt.Printf("workflow result for id=%s: %v\n", instanceID, result)
		if result.FailureDetails != nil {
			fmt.Printf("failure: id=%s type=%s message=%s stackTrace=%v\n",
				instanceID, result.FailureDetails.ErrorType, result.FailureDetails.ErrorMessage, result.FailureDetails.StackTrace)
		}
		if result.Output != nil {
			fmt.Printf("output: id=%s %s\n", instanceID, result.Output.GetValue())
		}
	}

	fmt.Println("worker running, waiting for shutdown signal")
	<-ctx.Done()
	fmt.Println("workflow worker successfully shutdown")
	agentConn.Close()
}

func InitRegistry() (*workflow.Registry, dapr.Client) {
	r := workflow.NewRegistry()

	if err := r.AddWorkflow(OrchestrationWorkflow); err != nil {
		log.Fatal(err)
	}
	fmt.Println("OrchestrationWorkflow registered")

	if err := r.AddActivity(AgentActivity); err != nil {
		log.Fatal(err)
	}
	fmt.Println("AgentActivity registered")

	client := daprutil.MustNewClient()

	return r, client

}
