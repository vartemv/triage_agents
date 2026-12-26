package agents

import (
	"context"
	"errors"
	"log"
	"net"
	"os"
	"strconv"
	"time"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/dapr/go-sdk/service/common"
	daprdgrpc "github.com/dapr/go-sdk/service/grpc"
	"github.com/google/uuid"
	"github.com/vartemv/triage-agents/internal/agents"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model"
	"github.com/vartemv/triage-agents/internal/store"
	"google.golang.org/grpc"
)

const (
	auditPubsubComponentName = "incidentspubsub"
	auditLogTopic            = "auditlog"
	latencyLogTopic          = "latencylog"
	criticAgentName          = "critic-agent"
)

// idempotencyDisabled is the "without idempotency keys" arm of the
// Idempotency experiment: when true, AnalyzeAndRecord skips the
// lock+cache short-circuit entirely and calls the LLM fresh on every
// invocation, so duplicate deliveries (retries, workflow replays,
// redelivered pub/sub messages) turn into duplicate real LLM calls instead
// of being collapsed into one.
var idempotencyDisabled, _ = strconv.ParseBool(os.Getenv("DISABLE_IDEMPOTENCY"))

type agentServer struct {
	agent     agents.Agent
	agentName string
	cache     store.CacheStore
	reports   store.ReportStore
	dClient   dapr.Client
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
	server := NewAgentServer(agent, agentName, cache, reports, dClient)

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
func NewAgentServer(agent agents.Agent, agentName string, cache store.CacheStore, reports store.ReportStore, dClient dapr.Client) pb.ReportHandlerServer {
	return &agentServer{agent: agent, agentName: agentName, cache: cache, reports: reports, dClient: dClient}
}

func (s *agentServer) Analyze(ctx context.Context, incident *pb.Incident) (*pb.Report, error) {
	report, err := AnalyzeAndRecord(ctx, s.agent, s.agentName, ToModelIncident(incident), s.cache, s.reports, s.dClient, nil)
	if err != nil {
		return nil, err
	}
	return toPBReport(report), nil
}

// publishAuditInput and publishAuditOutput each append one entry to the
// append-only audit log (see AuditInputEvent/AuditOutputEvent), as two
// separate pub/sub events rather than a single combined record, so the
// moment an agent started on an incident and the moment it produced a
// result show up as distinct entries in the log.
func PublishAuditInput(ctx context.Context, dClient dapr.Client, agentName string, incident model.Incident, expectedSet []string) {
	event := model.AuditInputEvent{
		AgentName:   agentName,
		Incident:    incident,
		ExpectedSet: expectedSet,
		Timestamp:   time.Now(),
	}
	if err := dClient.PublishEvent(ctx, auditPubsubComponentName, auditLogTopic, event); err != nil {
		log.Printf("[%s] audit log (input) publish failed incident=%s: %v", agentName, incident.IncidentID, err)
	}
}

func PublishAuditOutput(ctx context.Context, dClient dapr.Client, agentName string, incidentID string, report model.Report) {
	event := model.AuditOutputEvent{
		AgentName:  agentName,
		IncidentID: incidentID,
		Report:     report,
		Timestamp:  time.Now(),
	}
	if err := dClient.PublishEvent(ctx, auditPubsubComponentName, auditLogTopic, event); err != nil {
		log.Printf("[%s] audit log (output) publish failed incident=%s: %v", agentName, incidentID, err)
	}
}

func PollCache(ctx context.Context, cache store.CacheStore, key string, agentName string) (model.Report, bool) {
	if ok, cached, err := cache.GetReport(ctx, key); err != nil {
		log.Printf("[%s] cache lookup failed for %s: %v", agentName, key, err)
		return model.Report{}, false
	} else if ok {
		log.Printf("[%s] cache HIT for %s, report=%+v", agentName, key, cached)
		return cached, true
	} else {
		log.Printf("[%s] cache MISS for %s", agentName, key)
		return model.Report{}, false
	}
}

func analyzeAndRecord(ctx context.Context, agent agents.Agent, agentName string, incident model.Incident, cache store.CacheStore, reports store.ReportStore, key string) (model.Report, error) {
	log.Printf("[%s] calling Analyze for incident=%s input=%+v", agentName, incident.IncidentID, incident)
	report, err := agent.Analyze(ctx, incident)
	if err != nil {
		log.Printf("[%s] Analyze failed for incident=%s: %v", agentName, incident.IncidentID, err)
		return model.Report{}, err
	}
	log.Printf("[%s] Analyze succeeded for incident=%s output=%+v", agentName, incident.IncidentID, report)

	if err := reports.AddReport(ctx, incident.IncidentID, agentName, report); err != nil {
		log.Printf("[%s] ReportStore.AddReports failed for incident=%s: %v", agentName, incident.IncidentID, err)
		return model.Report{}, err
	}

	if err := cache.AddReport(ctx, key, report); err != nil {
		log.Printf("[%s] cache write failed for %s: %v", agentName, key, err)
	} else {
		log.Printf("[%s] cache write succeeded for %s", agentName, key)
	}

	log.Printf("[%s] ReportStore.AddReports succeeded for incident=%s", agentName, incident.IncidentID)

	return report, nil
}

func returnWithLog(ctx context.Context, dClient dapr.Client, agentName string, incident model.Incident, report model.Report, err error) (model.Report, error) {
	PublishAuditOutput(ctx, dClient, agentName, incident.IncidentID, report)
	if agentName == criticAgentName {
		publishIncidentCompleted(ctx, dClient, incident.IncidentID, report)
	}
	return report, err
}

func publishIncidentCompleted(ctx context.Context, dClient dapr.Client, incidentID string, report model.Report) {
	event := model.IncidentCompletedEvent{
		IncidentID: incidentID,
		Decision:   model.ExtractDecision(report.Summary),
		Timestamp:  time.Now(),
	}
	if err := dClient.PublishEvent(ctx, auditPubsubComponentName, latencyLogTopic, event); err != nil {
		log.Printf("[%s] latency log (completed) publish failed incident=%s: %v", criticAgentName, incidentID, err)
	}
}

// AnalyzeAndRecord runs an agent's analysis with cache short-circuiting and
// persists the result into the shared ReportStore, so every caller (gRPC
// service invocation from orchestration, or a pub/sub handler in
// choreography) gets both idempotency and findings persistence for free.
func AnalyzeAndRecord(ctx context.Context, agent agents.Agent, agentName string, incident model.Incident, cache store.CacheStore, reports store.ReportStore, dClient dapr.Client, expectedSet []string) (model.Report, error) {

	log.Printf("[%s] Checking expected set :  %s", agentName, expectedSet)
	PublishAuditInput(ctx, dClient, agentName, incident, expectedSet)

	key := agentName + ":" + incident.IncidentID

	if idempotencyDisabled {
		log.Printf("[%s] idempotency disabled, calling LLM unconditionally for incident=%s", agentName, incident.IncidentID)
		report, err := analyzeAndRecord(ctx, agent, agentName, incident, cache, reports, key)
		return returnWithLog(ctx, dClient, agentName, incident, report, err)
	}

	lockOwner := uuid.NewString()

	lockReq := &dapr.LockRequest{
		ResourceID:      key,       // the key
		LockOwner:       lockOwner, // unique per process/call, needed to safely unlock
		ExpiryInSeconds: 60,        // the TTL
	}

	resp, err := dClient.TryLockAlpha1(ctx, "lockstore", lockReq)

	if err != nil {
		log.Printf("[%s] lock acquisition failed, still proceding with the LLM call %s: %v", agentName, key, err)
		resp = &dapr.LockResponse{Success: true}
	}

	if resp.Success {

		cached, found := PollCache(ctx, cache, key, agentName)

		if found {
			return returnWithLog(ctx, dClient, agentName, incident, cached, nil)
		}

		report, err := analyzeAndRecord(ctx, agent, agentName, incident, cache, reports, key)
		resp, unlockeErr := dClient.UnlockAlpha1(ctx, "lockstore", &dapr.UnlockRequest{ResourceID: key, LockOwner: lockOwner})
		if unlockeErr != nil {
			log.Printf("[%s] unlock failed %v", agentName, unlockeErr)
		} else {
			log.Printf("[%s] unlock succeded, status %d", agentName, resp.StatusCode)
		}
		return returnWithLog(ctx, dClient, agentName, incident, report, err)
	} else {
		for range 3 {
			cached, found := PollCache(ctx, cache, key, agentName)

			if found {
				return returnWithLog(ctx, dClient, agentName, incident, cached, nil)
			}
			time.Sleep(5 * time.Second)
		}

		log.Printf("[%s] Assuming revious owner died, calling LLM for incident =%s", agentName, incident.IncidentID)

		report, err := analyzeAndRecord(ctx, agent, agentName, incident, cache, reports, key)
		return returnWithLog(ctx, dClient, agentName, incident, report, err)
	}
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
