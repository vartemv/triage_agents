package agents

import (
	"context"
	"fmt"

	"github.com/vartemv/triage-agents/internal/agents"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/store"
)

type agentServer struct {
	agent     agents.Agent
	agentName string
	cache     store.CacheStore
	pb.UnimplementedReportHandlerServer
}

// NewAgentServer wraps any Agent implementation as a gRPC ReportHandlerServer.
func NewAgentServer(agent agents.Agent, agentName string, cache store.CacheStore) pb.ReportHandlerServer {
	return &agentServer{agent: agent, agentName: agentName, cache: cache}
}

func (s *agentServer) Analyze(ctx context.Context, incident *pb.Incident) (*pb.Report, error) {

	cacheKey := s.agentName + ":" + incident.IncidentId

	if ok, cached, err := s.cache.GetReport(ctx, cacheKey); err != nil {
		fmt.Println(fmt.Errorf("%s", err.Error()))
	} else if ok {
		return toPBReport(cached), nil
	}

	report, err := s.agent.Analyze(ctx, toModelIncident(incident))
	if err != nil {
		return nil, err
	}

	if err = s.cache.AddReport(ctx, cacheKey, report); err != nil {
		fmt.Println(fmt.Errorf("%s", err.Error()))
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
