// Package imagegen generates an AI cover image for a digest post via
// fal.ai's FLUX.1 [schnell] model (https://fal.ai/models/fal-ai/flux/schnell):
// about $0.003 per image, the cheapest verified option found for this
// project. There is no official Go SDK, so this is plain net/http against
// fal's queue API (submit, poll status, fetch result, download the image).
//
// This is best-effort: the caller (main.go) is expected to fall back to the
// free, deterministic internal/cover banner if Generate fails or times out,
// the same way a cover.Generate failure never fails the whole run.
package imagegen

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// falSubmitURL is a var, not a const, so tests can point it at an
// httptest.Server instead of the real fal.ai queue.
var falSubmitURL = "https://queue.fal.run/fal-ai/flux/schnell"

const (
	imageSize       = "landscape_16_9"
	outputFormat    = "png" // keeps every post's cover the same file type regardless of source
	maxPollAttempts = 30    // FLUX schnell is a few-second model; 30s of polling is generous
)

// pollInterval is a var, not a const, so tests can set it to 0 instead of
// waiting out real polling delays.
var pollInterval = 1 * time.Second

// FalClient generates images via fal.ai's FLUX.1 [schnell] model.
type FalClient struct {
	apiKey string
	http   *http.Client
}

// NewFalClient builds a client against the real fal.ai API.
func NewFalClient(apiKey string) *FalClient {
	return &FalClient{apiKey: apiKey, http: &http.Client{Timeout: 20 * time.Second}}
}

// CoverPrompt builds a text-to-image prompt for a digest post's cover,
// deliberately asking for no text/letters: fast image models render legible
// text unreliably, and the result would need to overlay the real title
// anyway, so the AI image is an abstract theme illustration, not a banner
// with the headline baked in.
func CoverPrompt(title string) string {
	return fmt.Sprintf(
		"Minimalist dark navy and teal tech illustration for a cybersecurity blog post titled %q. "+
			"Abstract network, circuit, or digital security visual motif, clean editorial style, "+
			"16:9. No text, no letters, no words, no logos, no watermark.",
		title,
	)
}

type submitRequest struct {
	Prompt       string `json:"prompt"`
	ImageSize    string `json:"image_size"`
	OutputFormat string `json:"output_format"`
	NumImages    int    `json:"num_images"`
}

type submitResponse struct {
	StatusURL   string `json:"status_url"`
	ResponseURL string `json:"response_url"`
}

type statusResponse struct {
	Status string `json:"status"`
}

type resultResponse struct {
	Images []struct {
		URL string `json:"url"`
	} `json:"images"`
}

// Generate submits prompt to fal.ai, waits for the image, and returns its
// PNG bytes.
func (c *FalClient) Generate(ctx context.Context, prompt string) ([]byte, error) {
	submitted, err := c.submit(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("submit: %w", err)
	}
	if err := c.awaitCompletion(ctx, submitted.StatusURL); err != nil {
		return nil, fmt.Errorf("await completion: %w", err)
	}
	imageURL, err := c.fetchResultURL(ctx, submitted.ResponseURL)
	if err != nil {
		return nil, fmt.Errorf("fetch result: %w", err)
	}
	data, err := c.download(ctx, imageURL)
	if err != nil {
		return nil, fmt.Errorf("download image: %w", err)
	}
	return data, nil
}

func (c *FalClient) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Key "+c.apiKey)
	return c.http.Do(req)
}

func (c *FalClient) submit(ctx context.Context, prompt string) (submitResponse, error) {
	body, err := json.Marshal(submitRequest{
		Prompt:       prompt,
		ImageSize:    imageSize,
		OutputFormat: outputFormat,
		NumImages:    1,
	})
	if err != nil {
		return submitResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, falSubmitURL, strings.NewReader(string(body)))
	if err != nil {
		return submitResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.do(req)
	if err != nil {
		return submitResponse{}, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return submitResponse{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return submitResponse{}, fmt.Errorf("fal returned status %d: %s", resp.StatusCode, truncate(string(respBody), 300))
	}
	var parsed submitResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return submitResponse{}, fmt.Errorf("decode submit response: %w", err)
	}
	if parsed.StatusURL == "" || parsed.ResponseURL == "" {
		return submitResponse{}, fmt.Errorf("submit response missing status_url/response_url: %s", truncate(string(respBody), 300))
	}
	return parsed, nil
}

func (c *FalClient) awaitCompletion(ctx context.Context, statusURL string) error {
	for attempt := 0; attempt < maxPollAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, statusURL, nil)
		if err != nil {
			return err
		}
		resp, err := c.do(req)
		if err != nil {
			return err
		}
		var status statusResponse
		decodeErr := json.NewDecoder(resp.Body).Decode(&status)
		resp.Body.Close()
		if decodeErr != nil {
			return fmt.Errorf("decode status response: %w", decodeErr)
		}
		switch status.Status {
		case "COMPLETED":
			return nil
		case "ERROR":
			return fmt.Errorf("fal reported status ERROR")
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
	return fmt.Errorf("timed out waiting for completion after %d attempts", maxPollAttempts)
}

func (c *FalClient) fetchResultURL(ctx context.Context, responseURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, responseURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var parsed resultResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", fmt.Errorf("decode result response: %w", err)
	}
	if len(parsed.Images) == 0 || parsed.Images[0].URL == "" {
		return "", fmt.Errorf("result response had no image URL")
	}
	return parsed.Images[0].URL, nil
}

func (c *FalClient) download(ctx context.Context, imageURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req) // no auth needed for the hosted file
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("image download returned status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
