package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/dapr/durabletask-go/workflow"
	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	sidecar = "localhost:50001"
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

	// Start workflow test
	// Set the start time to the current time to not wait for the workflow to
	// "start". This is useful for increasing the throughput of creating
	// workflows.
	// workflow.WithStartTime(time.Now())

	dl := dataloader.NewDirJSONLoader(os.DirFS("."), "data/bundles/incidents")
	incidents, err := dl.Load(ctx)
	if err != nil {
		log.Fatalf("failed to load incidents: %v", err)
	}
	if len(incidents) == 0 {
		log.Fatal("no incidents found in data/bundles/incidents")
	}
	input := model.ToPBIncident(incidents[0])

	instanceID, err := wclient.ScheduleWorkflow(ctx, "OrchestrationWorkflow", workflow.WithInstanceID(input.IncidentId), workflow.WithInput(input))
	if err != nil {
		log.Fatalf("failed to start workflow: %v", err)
	}
	fmt.Printf("workflow started with id: %v\n", instanceID)

	result, err := wclient.WaitForWorkflowCompletion(ctx, instanceID, workflow.WithFetchPayloads(true))
	if err != nil {
		log.Fatalf("failed to wait for workflow: %v", err)
	}
	fmt.Printf("workflow result: %v\n", result)
	if result.FailureDetails != nil {
		fmt.Printf("failure: type=%s message=%s stackTrace=%v\n",
			result.FailureDetails.ErrorType, result.FailureDetails.ErrorMessage, result.FailureDetails.StackTrace)
	}
	if result.Output != nil {
		fmt.Printf("output: %s\n", result.Output.GetValue())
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

	client, err := dapr.NewClient()
	if err != nil {
		log.Fatal(err)
	}

	return r, client

}
