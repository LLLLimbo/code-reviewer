package main

import (
	"embed"
	"os"
	"strings"
)

//go:embed prompts.md
var embeddedPrompts string

// Silence static analyzers that don't understand go:embed usage requiring the import.
var _ embed.FS

// readPrompts returns the embedded prompts by default.
// If a local file named "prompts.md" exists in the working directory,
// it is used as an override to allow optional customization.
func readPrompts() string {
	if b, err := os.ReadFile("prompts.md"); err == nil && len(b) > 0 {
		return string(b)
	}
	return embeddedPrompts
}

// preparePromptWithVars loads the prompt template (embedded by default) and
// replaces all occurrences of ${key} with provided values.
func preparePromptWithVars(vars map[string]string) (string, error) {
	text := readPrompts()
	for k, v := range vars {
		placeholder := "${" + k + "}"
		text = strings.ReplaceAll(text, placeholder, strings.TrimSpace(v))
	}
	return text, nil
}

// preparePrompt keeps backward compatibility for push events using only commit_id
func preparePrompt(commitID string) (string, error) {
	return preparePromptWithVars(map[string]string{
		"commit_id": strings.TrimSpace(commitID),
	})
}
