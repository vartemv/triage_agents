package main

import (
	"context"

	"github.com/dapr/durabletask-go/workflow"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/store"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

type Finding struct {
	IncidentID string
	AgentName  string
	Report     model.Report
}

type AgentInput struct {
	AgentName string
	Incident  *pb.Incident
}

func OrchestrationWorkflow(ctx *workflow.WorkflowContext) (any, error) {

	var input pb.Incident
	if err := ctx.GetInput(&input); err != nil {
		return nil, err
	}

	agentNames := []string{"evidence-agent", "threatintel-agent"}
	tasks := make([]workflow.Task, len(agentNames))
	reports := make([]model.Report, len(agentNames))

	for i, agent := range agentNames {
		tasks[i] = ctx.CallActivity(AgentActivity, workflow.WithActivityInput(AgentInput{AgentName: agent, Incident: &input}))
	}

	// Tasks and agentNames are synchronised by index so we can get agents in the right order
	for i, task := range tasks {
		if err := task.Await(&reports[i]); err != nil {
			return nil, err
		}

		agentFinding := Finding{IncidentID: input.IncidentId, Report: reports[i], AgentName: agentNames[i]}
		if err := ctx.CallActivity(SaveFindingActivity, workflow.WithActivityInput(agentFinding)).Await(nil); err != nil {
			return nil, err
		}

	}

	var criticOutput model.Report
	if err := ctx.CallActivity(AgentActivity, workflow.WithActivityInput(AgentInput{AgentName: "critic-agent", Incident: &input})).Await(&criticOutput); err != nil {
		return nil, err
	}

	return criticOutput, nil
}

func invokeAgent(ctx context.Context, appID string, incident *pb.Incident) (*pb.Report, error) {
	conn, err := grpc.NewClient("localhost:50001", grpc.WithTransportCredentials(insecure.NewCredentials()))

	if err != nil {
		return nil, err
	}
	defer conn.Close()

	client := pb.NewReportHandlerClient(conn)

	outCtx := metadata.AppendToOutgoingContext(ctx, "dapr-app-id", appID)

	return client.Analyze(outCtx, incident)
}

func getReport(ctx workflow.ActivityContext, input AgentInput) (*pb.Report, error) {

	report, err := invokeAgent(context.Background(), input.AgentName, input.Incident)

	if err != nil {
		return nil, err
	}

	return report, nil
}

func AgentActivity(ctx workflow.ActivityContext) (any, error) {
	var input AgentInput
	if err := ctx.GetInput(&input); err != nil {
		return nil, err
	}
	return getReport(ctx, input)
}

func toPBIncident(inc model.Incident) pb.Incident {
	return pb.Incident{
		IncidentId: inc.IncidentID,
		Alert: &pb.Alert{
			Timestamp: inc.Alert.Timestamp,
			Rule:      inc.Alert.Rule,
			SrcIp:     inc.Alert.SrcIP,
			DstIp:     inc.Alert.DstIP,
			DstPort:   inc.Alert.DstPort,
		},
		Telemetry: inc.Telemetry,
	}
}

var SaveFindingActivity func(workflow.ActivityContext) (any, error)

func NewSaveFindingActivity(s store.ReportStore) func(workflow.ActivityContext) (any, error) {
	return func(ctx workflow.ActivityContext) (any, error) {
		var in Finding
		if err := ctx.GetInput(&in); err != nil {
			return nil, err
		}
		return nil, s.AddReports(ctx.Context(), in.IncidentID, in.AgentName, in.Report)
	}
}
