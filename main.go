package main

import (
	"context"
	"fmt"
	"os"

	"github.com/vartemv/triage-agents/cmd/agents"
	"github.com/vartemv/triage-agents/internal/llm"
	"github.com/vartemv/triage-agents/internal/model/dataloader"
)

func main() {

	pc, c, err := InitDependencies()
	if err != nil {
		fmt.Println(err.Error())
		return
	}

	dl := dataloader.NewDirJSONLoader(os.DirFS("."), "data/bundles/incidents")

	incidents, err := dl.Load(context.Background())
	if err != nil {
		fmt.Println(err.Error())
		return
	}
	evidenceAgent := agents.NewEvidenceAgent("evidence", pc, c)
	report, err := evidenceAgent.Analyze(context.Background(), incidents[0])
	if err != nil {
		fmt.Println(err.Error())
		return
	}
	fmt.Printf("%v", report)
}

func InitDependencies() (*llm.PromptCreator, *llm.LLMClient, error) {
	pc, err := llm.NewPromptCreator()
	if err != nil {
		return nil, nil, err
	}

	c := llm.NewClient()
	return pc, c, nil
}
