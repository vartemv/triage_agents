package main

import (
	"context"
	"fmt"
	"os"

	"github.com/vartemv/triage-agents/cmd/agents"
	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
	"github.com/vartemv/triage-agents/internal/store"
)

func main() {

	pc, c, err := InitDependencies()
	if err != nil {
		fmt.Println(err.Error())
		return
	}

	dl := dataloader.NewDirJSONLoader(os.DirFS("."), "data/bundles/incidents")
	dlCSV := dataloader.NewDirCSVLoader(os.DirFS("."), "data/reputation/ipblocklist_aggressive.csv")
	store := store.NewInMemoryStore()

	incidents, err := dl.Load(context.Background())
	if err != nil {
		fmt.Println(err.Error())
		return
	}
	evidenceAgent := agents.NewEvidenceAgent("evidence-agent", pc, c)
	report, err := evidenceAgent.Analyze(context.Background(), incidents[0])
	if err != nil {
		fmt.Println(err.Error())
		return
	}
	fmt.Printf("%v \n", report)
	store.AddReports(context.Background(), incidents[0].IncidentID, "evidence-agent", report)
	csv, err := dlCSV.Load(context.Background())
	if err != nil {
		fmt.Println(err.Error())
		return
	}

	threatIntel := agents.NewThreatIntelAgent("threatintel-agent", csv)
	report, err = threatIntel.Analyze(context.Background(), incidents[0])
	if err != nil {
		fmt.Println(err.Error())
		return
	}
	// fmt.Printf("%v", report)
	store.AddReports(context.Background(), incidents[0].IncidentID, "threatintel-agent", report)

	// reports, err := store.GetReports(context.Background(), incidents[0].IncidentID)
	// fmt.Printf("%v\n", reports[0].Summary)

	critic := agents.NewCriticAgent("critic", pc, c, store)

	report, err = critic.Analyze(context.Background(), incidents[0])
	if err != nil {
		fmt.Println(err.Error())
		return
	}
	fmt.Printf("%v\n", report)
}

func InitDependencies() (*llm.PromptCreator, *llm.LLMClient, error) {
	pc, err := llm.NewPromptCreator()
	if err != nil {
		return nil, nil, err
	}

	c := llm.NewClient()
	return pc, c, nil
}
