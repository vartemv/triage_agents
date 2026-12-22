package main

import (
	"context"
	"log"

	"github.com/dapr/durabletask-go/workflow"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model"
	"google.golang.org/grpc/metadata"
)

type AgentInput struct {
	AgentName string
	Incident  *pb.Incident
}

func OrchestrationWorkflow(ctx *workflow.WorkflowContext) (any, error) {

	var input pb.Incident
	if err := ctx.GetInput(&input); err != nil {
		return nil, err
	}
	log.Printf("[orchestration] workflow started incident=%s", input.IncidentId)

	agentNames := []string{"evidence-agent", "threatintel-agent"}
	tasks := make([]workflow.Task, len(agentNames))
	reports := make([]model.Report, len(agentNames))

	for i, agent := range agentNames {
		tasks[i] = ctx.CallActivity(AgentActivity, workflow.WithActivityInput(AgentInput{AgentName: agent, Incident: &input}))
	}

	// Tasks and agentNames are synchronised by index so we can get agents in the right order.
	// AgentActivity's underlying gRPC call already persists each report into the
	// ReportStore (see AnalyzeAndRecord in cmd/agents/server.go), so there's no
	// separate save step needed here.
	for i, task := range tasks {
		if err := task.Await(&reports[i]); err != nil {
			log.Printf("[orchestration] incident=%s agent=%s activity failed: %v", input.IncidentId, agentNames[i], err)
			return nil, err
		}
		log.Printf("[orchestration] incident=%s agent=%s report=%+v", input.IncidentId, agentNames[i], reports[i])
	}

	var criticOutput model.Report
	if err := ctx.CallActivity(AgentActivity, workflow.WithActivityInput(AgentInput{AgentName: "critic-agent", Incident: &input})).Await(&criticOutput); err != nil {
		log.Printf("[orchestration] incident=%s critic activity failed: %v", input.IncidentId, err)
		return nil, err
	}

	log.Printf("[orchestration] workflow completed incident=%s decision=%+v", input.IncidentId, criticOutput)
	return criticOutput, nil
}

func invokeAgent(ctx context.Context, appID string, incident *pb.Incident) (*pb.Report, error) {

	client := pb.NewReportHandlerClient(agentConn)

	outCtx := metadata.AppendToOutgoingContext(ctx, "dapr-app-id", appID)

	return client.Analyze(outCtx, incident)
}

func getReport(ctx workflow.ActivityContext, input AgentInput) (*pb.Report, error) {
	log.Printf("[orchestration] activity invoking agent=%s incident=%s", input.AgentName, input.Incident.IncidentId)

	report, err := invokeAgent(ctx.Context(), input.AgentName, input.Incident)

	if err != nil {
		log.Printf("[orchestration] activity agent=%s incident=%s failed: %v", input.AgentName, input.Incident.IncidentId, err)
		return nil, err
	}
	log.Printf("[orchestration] activity agent=%s incident=%s report=%+v", input.AgentName, input.Incident.IncidentId, report)

	return report, nil
}

func AgentActivity(ctx workflow.ActivityContext) (any, error) {
	var input AgentInput
	if err := ctx.GetInput(&input); err != nil {
		return nil, err
	}
	return getReport(ctx, input)
}
