package agents

import (
	"context"
	"errors"
	"log"
	"net"
	"os"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/dapr/go-sdk/service/common"
	daprdgrpc "github.com/dapr/go-sdk/service/grpc"
	"github.com/vartemv/triage-agents/internal/agents"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/store"
	"google.golang.org/grpc"
)

type agentServer struct {
	agent     agents.Agent
	agentName string
	cache     store.CacheStore
	reports   store.ReportStore
	pb.UnimplementedReportHandlerServer
}

// Subscription pairs a pub/sub subscription with the handler that should run
// for events it delivers, so a single agent server can listen on more than
// one topic (e.g. critic-agent needs both "findings" and "expectedset").
type Subscription struct {
	Sub     *common.Subscription
	Handler common.TopicEventHandler
}

func RegisterAgentServer(agent agents.Agent, agentName string, cache store.CacheStore, reports store.ReportStore, dClient dapr.Client, subs ...Subscription) error {
	server := NewAgentServer(agent, agentName, cache, reports)

	port := os.Getenv("PORT")
	if port == "" {
		log.Fatalf("Port was not specified")
		return errors.New("Port was not specified")
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatal(err)
		return err
	}

	grpcServer := grpc.NewServer()
	pb.RegisterReportHandlerServer(grpcServer, server)

	svc := daprdgrpc.NewServiceWithGrpcServer(lis, grpcServer)

	for _, s := range subs {
		if err := svc.AddTopicEventHandler(s.Sub, s.Handler); err != nil {
			log.Fatalf("error adding topic subscription: %v", err)
		}
	}

	log.Printf("%s listening on :%s", agentName, port)
	if err := svc.Start(); err != nil {
		log.Fatal(err)
		return err
	}
	return nil
}

// NewAgentServer wraps any Agent implementation as a gRPC ReportHandlerServer.
func NewAgentServer(agent agents.Agent, agentName string, cache store.CacheStore, reports store.ReportStore) pb.ReportHandlerServer {
	return &agentServer{agent: agent, agentName: agentName, cache: cache, reports: reports}
}

func (s *agentServer) Analyze(ctx context.Context, incident *pb.Incident) (*pb.Report, error) {
	report, err := AnalyzeAndRecord(ctx, s.agent, s.agentName, ToModelIncident(incident), s.cache, s.reports)
	if err != nil {
		return nil, err
	}
	return toPBReport(report), nil
}

// AnalyzeAndRecord runs an agent's analysis with cache short-circuiting and
// persists the result into the shared ReportStore, so every caller (gRPC
// service invocation from orchestration, or a pub/sub handler in
// choreography) gets both idempotency and findings persistence for free.
func AnalyzeAndRecord(ctx context.Context, agent agents.Agent, agentName string, incident model.Incident, cache store.CacheStore, reports store.ReportStore) (model.Report, error) {
	cacheKey := agentName + ":" + incident.IncidentID

	if ok, cached, err := cache.GetReport(ctx, cacheKey); err != nil {
		log.Printf("[%s] cache lookup failed for %s: %v", agentName, cacheKey, err)
	} else if ok {
		log.Printf("[%s] cache HIT for %s, report=%+v", agentName, cacheKey, cached)
		return cached, nil
	} else {
		log.Printf("[%s] cache MISS for %s", agentName, cacheKey)
	}

	log.Printf("[%s] calling Analyze for incident=%s input=%+v", agentName, incident.IncidentID, incident)
	report, err := agent.Analyze(ctx, incident)
	if err != nil {
		log.Printf("[%s] Analyze failed for incident=%s: %v", agentName, incident.IncidentID, err)
		return model.Report{}, err
	}
	log.Printf("[%s] Analyze succeeded for incident=%s output=%+v", agentName, incident.IncidentID, report)

	if err := cache.AddReport(ctx, cacheKey, report); err != nil {
		log.Printf("[%s] cache write failed for %s: %v", agentName, cacheKey, err)
	} else {
		log.Printf("[%s] cache write succeeded for %s", agentName, cacheKey)
	}

	if err := reports.AddReports(ctx, incident.IncidentID, agentName, report); err != nil {
		log.Printf("[%s] ReportStore.AddReports failed for incident=%s: %v", agentName, incident.IncidentID, err)
		return model.Report{}, err
	}
	log.Printf("[%s] ReportStore.AddReports succeeded for incident=%s", agentName, incident.IncidentID)

	return report, nil
}

func ToModelIncident(incident *pb.Incident) model.Incident {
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
