package providers

import (
	"time"
)

// BaseProvider provides common functionality for AI providers
type BaseProvider struct {
	name        string
	maxTokens   int
	temperature float64
	timeout     time.Duration
}

// RequestOptions for AI provider requests
type RequestOptions struct {
	MaxTokens   int
	Temperature float64
	Timeout     time.Duration
	SystemMsg   string
}

// Name returns the provider name
func (p *BaseProvider) Name() string {
	return p.name
}
