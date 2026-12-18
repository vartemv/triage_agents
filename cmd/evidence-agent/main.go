package main

import (
	"log"
	"net"
	"os"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/cmd/agents"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/store"
	"google.golang.org/grpc"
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

	cacheStore := store.NewCacheDaprStore(dClient, "llmcache")

	evidenceAgent := agents.NewEvidenceAgent("evidence", pc, client)
	server := agents.NewAgentServer(evidenceAgent, "evidence", cacheStore)

	port := os.Getenv("PORT")
	if port == "" {
		port = "50051"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatal(err)
	}

	grpcServer := grpc.NewServer()
	pb.RegisterReportHandlerServer(grpcServer, server)

	log.Printf("evidence-agent listening on :%s", port)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatal(err)
	}
}
