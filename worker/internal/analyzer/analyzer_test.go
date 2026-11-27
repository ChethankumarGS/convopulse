package analyzer

import (
	"context"
	"strings"
	"testing"
)

func TestIntentClassification(t *testing.T) {
	cases := []struct {
		name  string
		text  string
		intent string
	}{
		{"refund", "Customer: I was charged twice on my card and I want a refund for the duplicate charge.", "refund_request"},
		{"billing", "Customer: Can you explain this invoice line item on my billing statement?", "billing_inquiry"},
		{"tech", "Customer: The app keeps crashing and I can't access the login page, it shows an error.", "technical_support"},
		{"cancel", "Customer: I want to cancel my subscription and close my account.", "cancellation"},
		{"complaint", "Customer: This is unacceptable, the worst service I have ever experienced.", "complaint"},
		{"escalation", "Customer: Get me your manager right now, I want to escalate this.", "escalation"},
		{"account", "Customer: I need to update my email address and phone number.", "account_update"},
		{"sales", "Customer: We'd like a quote for the enterprise pricing plan and a demo.", "sales_inquiry"},
		{"general", "Customer: What time does the support desk open?", "general_inquiry"},
	}
	rules := NewRules()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := rules.Analyze(context.Background(), tc.text)
			if err != nil {
				t.Fatal(err)
			}
			if res.Intent != tc.intent {
				t.Fatalf("intent = %s, want %s", res.Intent, tc.intent)
			}
			if res.IntentConfidence <= 0 || res.IntentConfidence >= 1 {
				t.Fatalf("confidence out of range: %v", res.IntentConfidence)
			}
		})
	}
}

func TestActionItemsWithSpeakers(t *testing.T) {
	transcript := "Agent: I'm sorry about the double charge. I will raise a refund request today and I'll call you back tomorrow.\n" +
		"Customer: Please send me the confirmation email once it is processed.\n" +
		"Agent: You need to upload your KYC documents before we can finish."
	res, err := NewRules().Analyze(context.Background(), transcript)
	if err != nil {
		t.Fatal(err)
	}
	var owners []string
	for _, it := range res.ActionItems {
		owners = append(owners, it.Owner)
	}
	joined := strings.Join(owners, ",")
	if !strings.Contains(joined, "agent") || !strings.Contains(joined, "customer") {
		t.Fatalf("expected both agent and customer items, got %v", res.ActionItems)
	}
	foundRefund := false
	for _, it := range res.ActionItems {
		if it.Owner == "agent" && strings.Contains(strings.ToLower(it.Text), "refund") {
			foundRefund = true
		}
	}
	if !foundRefund {
		t.Fatalf("missing agent refund follow-up: %v", res.ActionItems)
	}
}

func TestComplianceDetectsRealCardOnly(t *testing.T) {
	// 4111 1111 1111 1111 passes Luhn; the other digit string does not.
	withCard := "Customer: my card number is 4111 1111 1111 1111, please fix this."
	res, _ := NewRules().Analyze(context.Background(), withCard)
	var kinds []string
	for _, s := range res.ComplianceSignals {
		kinds = append(kinds, s.Type)
		if s.Type == "payment_card_exposed" {
			if s.Severity != "critical" {
				t.Fatalf("card severity = %s", s.Severity)
			}
			if strings.Contains(s.Evidence, "4111 1111") {
				t.Fatalf("evidence not masked: %s", s.Evidence)
			}
		}
	}
	if !strings.Contains(strings.Join(kinds, ","), "payment_card_exposed") {
		t.Fatalf("card not detected: %v", kinds)
	}

	noCard := "Customer: my order 1234 5678 9012 3456 is late."
	res2, _ := NewRules().Analyze(context.Background(), noCard)
	for _, s := range res2.ComplianceSignals {
		if s.Type == "payment_card_exposed" {
			t.Fatalf("false positive card on non-Luhn digits")
		}
	}
}

func TestComplianceLegalProfanityHardship(t *testing.T) {
	transcript := "Customer: This is bullshit. I can't afford another charge and I will sue you in consumer court."
	res, _ := NewRules().Analyze(context.Background(), transcript)
	got := map[string]bool{}
	for _, s := range res.ComplianceSignals {
		got[s.Type] = true
	}
	for _, want := range []string{"profanity_or_abuse", "legal_threat", "customer_hardship"} {
		if !got[want] {
			t.Fatalf("missing %s in %v", want, res.ComplianceSignals)
		}
	}
}

func TestCleanTranscriptHasNoSignals(t *testing.T) {
	res, _ := NewRules().Analyze(context.Background(),
		"Customer: What are your support hours?\nAgent: We are open 9 to 6 on weekdays.")
	if len(res.ComplianceSignals) != 0 {
		t.Fatalf("unexpected signals: %v", res.ComplianceSignals)
	}
}

func TestSummaryIsBounded(t *testing.T) {
	long := "Customer: " + strings.Repeat("This is a very long complaint about many things. ", 40)
	res, _ := NewRules().Analyze(context.Background(), long)
	if len(res.Summary) > 280 {
		t.Fatalf("summary too long: %d", len(res.Summary))
	}
	if res.Summary == "" {
		t.Fatal("empty summary")
	}
}

func BenchmarkAnalyzeRules(b *testing.B) {
	transcript := "Agent: Thanks for calling, how can I help?\n" +
		"Customer: I was charged twice on my credit card this month and I want a refund.\n" +
		"Agent: I am sorry about that. I will raise a refund request right away and call you back tomorrow.\n" +
		"Customer: Please send me the confirmation email once it is processed."
	rules := NewRules()
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := rules.Analyze(ctx, transcript); err != nil {
			b.Fatal(err)
		}
	}
}
