package analyzer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Gemini calls the Google Generative Language API with a strict-JSON prompt
// and validates the shape of what comes back. It is only constructed when
// GEMINI_API_KEY is set; the key is never logged or embedded in output.
type Gemini struct {
	apiKey string
	model  string
	http   *http.Client
}

func NewGemini(apiKey, model string) *Gemini {
	if model == "" {
		model = "gemini-2.0-flash"
	}
	return &Gemini{
		apiKey: apiKey,
		model:  model,
		http:   &http.Client{Timeout: 25 * time.Second},
	}
}

func (g *Gemini) Name() string { return "gemini" }

const analysisPrompt = `You analyze customer-support conversations.
Return ONLY a JSON object with exactly these keys:
- "intent": one of refund_request, billing_inquiry, technical_support, cancellation, complaint, escalation, account_update, sales_inquiry, feedback, general_inquiry
- "intent_confidence": number between 0 and 1
- "summary": at most two sentences focused on the customer's need
- "action_items": array of {"text": string, "owner": "agent"|"customer"}
- "compliance_signals": array of {"type": string, "severity": "low"|"medium"|"high"|"critical", "evidence": string}
Flag payment card numbers, government IDs, profanity, legal threats, regulatory references, hardship and agent commitments. Mask card digits in evidence.

Conversation:
"""
`

type geminiRequest struct {
	Contents         []geminiContent `json:"contents"`
	GenerationConfig geminiGenCfg    `json:"generationConfig"`
}
type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}
type geminiPart struct {
	Text string `json:"text"`
}
type geminiGenCfg struct {
	ResponseMIMEType string  `json:"responseMimeType"`
	Temperature      float64 `json:"temperature"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

type llmPayload struct {
	Intent            string             `json:"intent"`
	IntentConfidence  float64            `json:"intent_confidence"`
	Summary           string             `json:"summary"`
	ActionItems       []ActionItem       `json:"action_items"`
	ComplianceSignals []ComplianceSignal `json:"compliance_signals"`
}

func (g *Gemini) Analyze(ctx context.Context, transcript string) (*Result, error) {
	start := time.Now()
	reqBody := geminiRequest{
		Contents: []geminiContent{{Parts: []geminiPart{{Text: analysisPrompt + transcript + "\n\"\"\""}}}},
		GenerationConfig: geminiGenCfg{
			ResponseMIMEType: "application/json",
			Temperature:      0.1,
		},
	}
	buf, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", g.model, g.apiKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gemini request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gemini status %d", resp.StatusCode)
	}
	var gr geminiResponse
	if err := json.NewDecoder(resp.Body).Decode(&gr); err != nil {
		return nil, fmt.Errorf("gemini decode: %w", err)
	}
	if len(gr.Candidates) == 0 || len(gr.Candidates[0].Content.Parts) == 0 {
		return nil, fmt.Errorf("gemini returned no content")
	}
	var p llmPayload
	if err := json.Unmarshal([]byte(gr.Candidates[0].Content.Parts[0].Text), &p); err != nil {
		return nil, fmt.Errorf("gemini payload not valid JSON: %w", err)
	}
	if p.Intent == "" {
		return nil, fmt.Errorf("gemini payload missing intent")
	}
	if p.ActionItems == nil {
		p.ActionItems = []ActionItem{}
	}
	if p.ComplianceSignals == nil {
		p.ComplianceSignals = []ComplianceSignal{}
	}
	return &Result{
		Intent:            p.Intent,
		IntentConfidence:  p.IntentConfidence,
		Summary:           p.Summary,
		ActionItems:       p.ActionItems,
		ComplianceSignals: p.ComplianceSignals,
		Engine:            "gemini",
		Model:             g.model,
		LatencyMs:         time.Since(start).Milliseconds(),
	}, nil
}

// WithFallback returns an Analyzer that tries primary first and records a
// rules-engine result (marked as a fallback) when primary fails, so a job
// never dies just because the LLM is unreachable.
func WithFallback(primary Analyzer, fallback Analyzer) Analyzer {
	return &fallbackAnalyzer{primary: primary, fallback: fallback}
}

type fallbackAnalyzer struct {
	primary  Analyzer
	fallback Analyzer
}

func (f *fallbackAnalyzer) Name() string { return f.primary.Name() + "+fallback" }

func (f *fallbackAnalyzer) Analyze(ctx context.Context, transcript string) (*Result, error) {
	res, err := f.primary.Analyze(ctx, transcript)
	if err == nil {
		return res, nil
	}
	res, ferr := f.fallback.Analyze(ctx, transcript)
	if ferr != nil {
		return nil, fmt.Errorf("primary: %v; fallback: %w", err, ferr)
	}
	res.Engine = "rules" // fallback recorded honestly; Model stays empty
	return res, nil
}
