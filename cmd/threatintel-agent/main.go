package main

import (
	"context"
	"log"
	"net"
	"os"

	dapr "github.com/dapr/go-sdk/client"
	"github.com/vartemv/triage-agents/cmd/agents"
	pb "github.com/vartemv/triage-agents/internal/grpc"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
	"github.com/vartemv/triage-agents/internal/store"
	"google.golang.org/grpc"
)

func main() {
	dl := dataloader.NewDirCSVLoader(os.DirFS("."), "data/reputation/ipblocklist_aggressive.csv")
	snapshot, err := dl.Load(context.Background())
	if err != nil {
		log.Fatal(err)
	}

	dClient, err := dapr.NewClient()
	if err != nil {
		log.Fatal(err)
	}

	cacheStore := store.NewCacheDaprStore(dClient, "llmcache")
	threatIntelAgent := agents.NewThreatIntelAgent("threat-intel", snapshot)
	server := agents.NewAgentServer(threatIntelAgent, "threat-intel", cacheStore)

	port := os.Getenv("PORT")
	if port == "" {
		port = "50052"
	}

	lis, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatal(err)
	}

	grpcServer := grpc.NewServer()
	pb.RegisterReportHandlerServer(grpcServer, server)

	log.Printf("threat-intel-agent listening on :%s", port)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatal(err)
	}
}
