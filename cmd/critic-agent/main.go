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

	reportStore := store.NewDaprStore(dClient, "statestore", 5)
	cacheStore := store.NewCacheDaprStore(dClient, "llmcache")

	criticAgent := agents.NewCriticAgent("critic", pc, client, reportStore)
	server := agents.NewAgentServer(criticAgent, "critic", cacheStore)

	port := os.Getenv("PORT")
	if port == "" {
		port = "50053"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatal(err)
	}

	grpcServer := grpc.NewServer()
	pb.RegisterReportHandlerServer(grpcServer, server)

	log.Printf("critic-agent listening on :%s", port)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatal(err)
	}
}
