package agents

import (
	"context"

	"github.com/vartemv/triage-agents/internal/agents"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model"
)

type agentServer struct {
	agent agents.Agent
	pb.UnimplementedReportHandlerServer
}

// NewAgentServer wraps any Agent implementation as a gRPC ReportHandlerServer.
func NewAgentServer(agent agents.Agent) pb.ReportHandlerServer {
	return &agentServer{agent: agent}
}

func (s *agentServer) Analyze(ctx context.Context, incident *pb.Incident) (*pb.Report, error) {
	report, err := s.agent.Analyze(ctx, toModelIncident(incident))
	if err != nil {
		return nil, err
	}
	return toPBReport(report), nil
}

func toModelIncident(incident *pb.Incident) model.Incident {
	alert := incident.GetAlert()
	return model.Incident{
		IncidentID: incident.GetIncidentId(),
		Alert: model.Alert{
			Timestamp: alert.GetTimestamp(),
			Rule:      alert.GetRule(),
			SrcIP:     alert.GetSrcIp(),
			DstIP:     alert.GetDstIp(),
			DstPort:   alert.GetDstPort(),
		},
		Telemetry: incident.GetTelemetry(),
	}
}

func toPBReport(report model.Report) *pb.Report {
	return &pb.Report{
		Summary: report.Summary,
	}
}
