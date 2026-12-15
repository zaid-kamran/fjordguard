package ai

import (
    "bytes"
    "encoding/json"
    "fmt"
    "net/http"
    "os"
    "time"
)

type OllamaClient struct {
    BaseURL string
    Model   string
    Client  *http.Client
}

func New() *OllamaClient {
    url := os.Getenv("OLLAMA_URL")
    if url == "" {
        url = "http://localhost:11434"
    }
    model := os.Getenv("OLLAMA_MODEL")
    if model == "" {
        model = "qwen2.5:1.5b"
    }
    return &OllamaClient{
        BaseURL: url,
        Model:   model,
        Client:  &http.Client{Timeout: 120 * time.Second},
    }
}

type generateRequest struct {
    Model  string `json:"model"`
    Prompt string `json:"prompt"`
    Stream bool   `json:"stream"`
    Format string `json:"format,omitempty"`
}

type generateResponse struct {
    Response string `json:"response"`
}

type GenerateResult struct {
    Response  string
    LatencyMs int64
    Model     string
}

func (o *OllamaClient) Generate(prompt string, format string) (GenerateResult, error) {
    body, err := json.Marshal(generateRequest{
        Model:  o.Model,
        Prompt: prompt,
        Stream: false,
        Format: format,
    })
    if err != nil {
        return GenerateResult{}, err
    }

    start := time.Now()
    resp, err := o.Client.Post(o.BaseURL+"/api/generate", "application/json", bytes.NewReader(body))
    latency := time.Since(start).Milliseconds()
    if err != nil {
        return GenerateResult{LatencyMs: latency, Model: o.Model}, fmt.Errorf("ollama unreachable: %w", err)
    }
    defer resp.Body.Close()

    if resp.StatusCode >= 400 {
        return GenerateResult{LatencyMs: latency, Model: o.Model}, fmt.Errorf("ollama returned status %d", resp.StatusCode)
    }

    var r generateResponse
    if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
        return GenerateResult{LatencyMs: latency, Model: o.Model}, err
    }

    return GenerateResult{
        Response:  r.Response,
        LatencyMs: latency,
        Model:     o.Model,
    }, nil
}
