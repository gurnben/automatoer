// Package provider builds LLM API clients for the classifier from
// the automatoer config. Supports OpenAI-compatible and Anthropic
// APIs via raw HTTP.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
)

// GenerateFunc is a function that sends a prompt to an LLM and returns
// the text response.
type GenerateFunc func(ctx context.Context, prompt string) (string, error)

// defaultProviderURLs maps provider names to their default API base URLs.
var defaultProviderURLs = map[string]string{
	"anthropic": "https://api.anthropic.com",
	"openai":    "https://api.openai.com",
}

// New creates a GenerateFunc from the given provider configuration.
// maxTokens caps the completion length; reasoning models need a generous
// budget so they can finish thinking and still emit the final answer.
func New(providerName, model, apiKey, baseURL string, maxTokens int) (GenerateFunc, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("API key is required for provider %q", providerName)
	}
	if model == "" {
		return nil, fmt.Errorf("model is required for provider %q", providerName)
	}
	if maxTokens <= 0 {
		maxTokens = 1024
	}

	if baseURL == "" {
		if u, ok := defaultProviderURLs[providerName]; ok {
			baseURL = u
		} else {
			return nil, fmt.Errorf("base_url is required for unknown provider %q", providerName)
		}
	}

	// No hardcoded client timeout: the caller's context (the classifier
	// timeout) governs cancellation, so long reasoning completions are
	// not cut off by a fixed 30s wall.
	client := &http.Client{}

	switch strings.ToLower(providerName) {
	case "anthropic":
		return anthropicGenerate(client, baseURL, model, apiKey, maxTokens), nil
	default:
		return openaiGenerate(client, baseURL, model, apiKey, maxTokens), nil
	}
}

// openaiGenerate returns a GenerateFunc for OpenAI-compatible APIs.
func openaiGenerate(client *http.Client, baseURL, model, apiKey string, maxTokens int) GenerateFunc {
	return func(ctx context.Context, prompt string) (string, error) {
		body := map[string]any{
			"model":       model,
			"max_tokens":  maxTokens,
			"temperature": 0,
			"messages": []map[string]string{
				{"role": "user", "content": prompt},
			},
		}
		data, _ := json.Marshal(body)

		url := strings.TrimSuffix(baseURL, "/") + "/v1/chat/completions"
		req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+apiKey)

		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()

		respBody, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBody))
		}
		slog.Debug("OpenAI-compat raw response", "body", string(respBody))

		var result struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(respBody, &result); err != nil {
			return "", fmt.Errorf("failed to parse response: %w", err)
		}
		if len(result.Choices) == 0 {
			return "", fmt.Errorf("no choices in response")
		}
		// Reasoning models (e.g. gemma thinking variants served by
		// llama.cpp) emit their chain of thought into reasoning_content
		// and may leave content empty, especially when the completion is
		// truncated. Prefer content; fall back to reasoning_content so the
		// parser still has something to work with.
		content := result.Choices[0].Message.Content
		if strings.TrimSpace(content) == "" {
			content = result.Choices[0].Message.ReasoningContent
		}
		return content, nil
	}
}

// anthropicGenerate returns a GenerateFunc for the Anthropic Messages API.
func anthropicGenerate(client *http.Client, baseURL, model, apiKey string, maxTokens int) GenerateFunc {
	return func(ctx context.Context, prompt string) (string, error) {
		body := map[string]any{
			"model":      model,
			"max_tokens": maxTokens,
			"messages": []map[string]string{
				{"role": "user", "content": prompt},
			},
		}
		data, _ := json.Marshal(body)

		url := strings.TrimSuffix(baseURL, "/") + "/v1/messages"
		req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(data))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")

		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()

		respBody, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("API error %d: %s", resp.StatusCode, string(respBody))
		}

		var result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(respBody, &result); err != nil {
			return "", fmt.Errorf("failed to parse response: %w", err)
		}
		if len(result.Content) == 0 {
			return "", fmt.Errorf("no content in response")
		}
		return result.Content[0].Text, nil
	}
}
