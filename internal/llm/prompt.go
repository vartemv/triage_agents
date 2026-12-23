package llm

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"text/template"
)

//go:embed prompts/*.tmpl
var templateFS embed.FS

// PromptCreator dynamically resolves system and user templates by agent name.
type PromptCreator struct {
	tmpl *template.Template
}

func NewPromptCreator() (*PromptCreator, error) {
	funcs := template.FuncMap{
		"join": strings.Join,
		"min": func(a, b int) int {
			if a < b {
				return a
			}
			return b
		},
		"toJSON": func(v any) string {
			b, err := json.MarshalIndent(v, "", "  ")
			if err != nil {
				return "{}"
			}
			return string(b)
		},
	}

	tmpl, err := template.New("root").Funcs(funcs).ParseFS(templateFS, "prompts/*.tmpl")
	if err != nil {
		return nil, fmt.Errorf("parse prompt templates: %w", err)
	}
	return &PromptCreator{tmpl: tmpl}, nil
}

// Build renders `<agentName>.system.tmpl` and `<agentName>.user.tmpl` for any arbitrary payload.
func (p *PromptCreator) Build(agentName string, data any) (system string, err error) {
	prompt, err := p.render(agentName+".tmpl", data)
	if err != nil {
		return "", err
	}
	return prompt, nil
}

func (p *PromptCreator) render(name string, data any) (string, error) {
	if p.tmpl.Lookup(name) == nil {
		return "", fmt.Errorf("missing prompt template: %s", name)
	}
	var buf bytes.Buffer
	if err := p.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		return "", fmt.Errorf("execute %s: %w", name, err)
	}
	return strings.TrimSpace(buf.String()), nil
}
