// Package analyzer extracts intent, action items and compliance signals
// from customer-interaction transcripts.
package analyzer

import "context"

// ActionItem is one follow-up detected in the conversation.
type ActionItem struct {
	Text  string `json:"text"`
	Owner string `json:"owner"` // agent | customer
}

// ComplianceSignal is a risk flag with the evidence that triggered it.
type ComplianceSignal struct {
	Type     string `json:"type"`
	Severity string `json:"severity"` // low | medium | high | critical
	Evidence string `json:"evidence"`
}

// Result is the structured analysis written to storage.
type Result struct {
	Intent            string             `json:"intent"`
	IntentConfidence  float64            `json:"intent_confidence"`
	Summary           string             `json:"summary"`
	ActionItems       []ActionItem       `json:"action_items"`
	ComplianceSignals []ComplianceSignal `json:"compliance_signals"`
	Engine            string             `json:"engine"`
	Model             string             `json:"model,omitempty"`
	LatencyMs         int64              `json:"latency_ms"`
}

// Analyzer turns one transcript into a Result.
type Analyzer interface {
	Analyze(ctx context.Context, transcript string) (*Result, error)
	Name() string
}
