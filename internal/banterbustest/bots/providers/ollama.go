package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gitlab.com/hmajid2301/banterbus/internal/banterbustest/bots"
)

// OllamaProvider implements AIProvider for Ollama local LLM
type OllamaProvider struct {
	BaseProvider
	endpoint string
	model    string
	client   *http.Client
}

// NewOllamaProvider creates a new Ollama provider instance
func NewOllamaProvider(model string) *OllamaProvider {
	if model == "" {
		model = "llama3.2:1b" // Default lightweight model
	}

	return &OllamaProvider{
		BaseProvider: BaseProvider{
			name:        "ollama",
			maxTokens:   50,
			temperature: 0.7,
			timeout:     10 * time.Second,
		},
		endpoint: "http://localhost:11434",
		model:    model,
		client:   &http.Client{Timeout: 15 * time.Second},
	}
}

// GenerateResponse sends a prompt to Ollama and returns the response
func (p *OllamaProvider) GenerateResponse(ctx context.Context, prompt string, opts ...bots.Option) (string, error) {
	options := &bots.RequestOptions{
		MaxTokens:   p.maxTokens,
		Temperature: p.temperature,
		Timeout:     p.timeout,
	}

	for _, opt := range opts {
		opt(options)
	}

	requestCtx, cancel := context.WithTimeout(ctx, options.Timeout)
	defer cancel()

	payload := map[string]interface{}{
		"model":  p.model,
		"prompt": prompt,
		"stream": false,
		"options": map[string]interface{}{
			"temperature": options.Temperature,
			"num_predict": options.MaxTokens,
		},
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(requestCtx, "POST", p.endpoint+"/api/generate", bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to call Ollama API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Ollama API returned status %d", resp.StatusCode)
	}

	var result struct {
		Response string `json:"response"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("failed to decode response: %w", err)
	}

	// Clean up response - take first line and trim whitespace
	response := strings.TrimSpace(strings.Split(result.Response, "\n")[0])
	if response == "" {
		return "No response", nil
	}

	return response, nil
}

// IsAvailable checks if Ollama is running and accessible
func (p *OllamaProvider) IsAvailable(ctx context.Context) bool {
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(checkCtx, "GET", p.endpoint+"/api/tags", nil)
	if err != nil {
		return false
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()

	return resp.StatusCode == http.StatusOK
}
