package analyzer

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// Rules is the deterministic analyzer. It always runs locally, needs no
// external API, and is the fallback when the LLM engine errors.
type Rules struct{}

func NewRules() *Rules { return &Rules{} }

func (Rules) Name() string { return "rules" }

type intentRule struct {
	intent  string
	weights map[string]float64
}

var intentRules = []intentRule{
	{"refund_request", map[string]float64{
		"refund": 3, "charged twice": 3, "double-charged": 3, "overcharged": 3,
		"money back": 2, "chargeback": 2, "reimburse": 2, "duplicate charge": 3,
	}},
	{"billing_inquiry", map[string]float64{
		"invoice": 2, "bill": 1.5, "billing": 2, "charge": 1, "payment": 1.5,
		"statement": 1.5, "price": 1, "pricing": 1.5, "fee": 1.5,
	}},
	{"technical_support", map[string]float64{
		"error": 2, "bug": 2, "not working": 3, "broken": 2, "crash": 2,
		"login": 1.5, "log in": 1.5, "password": 1.5, "can't access": 2,
		"cannot access": 2, "500": 1, "timeout": 1.5, "slow": 1, "down": 1.5,
	}},
	{"cancellation", map[string]float64{
		"cancel": 3, "cancellation": 3, "close my account": 3,
		"unsubscribe": 2.5, "end my subscription": 3, "deactivate": 2,
	}},
	{"complaint", map[string]float64{
		"unacceptable": 3, "terrible": 2.5, "worst": 2.5, "disappointed": 2,
		"frustrated": 2, "angry": 2, "ridiculous": 2.5, "pathetic": 2.5,
		"not acceptable": 3, "fed up": 2.5,
	}},
	{"escalation", map[string]float64{
		"manager": 2.5, "supervisor": 2.5, "escalate": 3,
		"senior": 1.5, "higher authority": 2.5,
	}},
	{"account_update", map[string]float64{
		"update my": 2.5, "change my": 2.5, "new address": 2.5,
		"email address": 2, "phone number": 2, "kyc": 2.5, "details": 1,
	}},
	{"sales_inquiry", map[string]float64{
		"pricing plan": 2.5, "upgrade": 2, "demo": 2, "trial": 1.5,
		"enterprise": 1.5, "quote": 2, "purchase": 2, "buy": 1.5,
	}},
	{"feedback", map[string]float64{
		"feedback": 3, "suggestion": 2.5, "feature request": 3,
		"would be nice": 2, "love it": 2, "great product": 2,
	}},
}

var wordRE = regexp.MustCompile(`[a-z0-9'-]+`)

// normalize lowercases and collapses whitespace so multi-word rules match.
func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

func scoreIntents(text string) map[string]float64 {
	norm := normalize(text)
	scores := map[string]float64{}
	for _, rule := range intentRules {
		for kw, w := range rule.weights {
			scores[rule.intent] += w * float64(strings.Count(norm, kw))
		}
	}
	return scores
}

func topIntent(scores map[string]float64) (string, float64) {
	best, bestScore := "general_inquiry", 0.0
	total := 0.0
	for intent, s := range scores {
		total += s
		if s > bestScore {
			best, bestScore = intent, s
		}
	}
	if bestScore == 0 {
		return "general_inquiry", 0.2
	}
	// Share of evidence behind the winning intent, lightly smoothed.
	conf := bestScore / (total + 1.0)
	if conf > 0.99 {
		conf = 0.99
	}
	return best, conf
}

// --- sentences & speakers -------------------------------------------------

var sentenceSplitRE = regexp.MustCompile(`(?m)[.!?]+\s+|\n+`)

type utterance struct {
	speaker  string // "agent", "customer" or ""
	sentence string
}

var speakerRE = regexp.MustCompile(`(?i)^(agent|support|representative|customer|caller|user|client)\s*:\s*(.*)$`)

func splitUtterances(text string) []utterance {
	var out []utterance
	for _, line := range strings.Split(text, "\n") {
		speaker := ""
		body := strings.TrimSpace(line)
		if m := speakerRE.FindStringSubmatch(body); m != nil {
			role := strings.ToLower(m[1])
			switch role {
			case "agent", "support", "representative":
				speaker = "agent"
			default:
				speaker = "customer"
			}
			body = strings.TrimSpace(m[2])
		}
		for _, s := range sentenceSplitRE.Split(body, -1) {
			s = strings.TrimSpace(s)
			if len(s) >= 3 {
				out = append(out, utterance{speaker: speaker, sentence: s})
			}
		}
	}
	return out
}

// --- action items ----------------------------------------------------------

var (
	agentCommitRE = regexp.MustCompile(`(?i)\b(i'?ll|i will|we'?ll|we will|let me|i'?m going to|i am going to|i can|allow me to)\b`)
	askAgentRE    = regexp.MustCompile(`(?i)\b(please|could you|can you|would you|i need you to|i want you to|make sure)\b`)
	askCustomerRE = regexp.MustCompile(`(?i)\b(you need to|you'?ll need to|you should|you have to|please (send|share|provide|upload|check))\b`)
	followUpRE    = regexp.MustCompile(`(?i)\b(follow up|call (you )?back|get back to|check (on|with)|verify|confirm|raise|process|escalate|refund|reset|send (you|the)|share|provide)\b`)
)

func extractActionItems(utts []utterance) []ActionItem {
	var items []ActionItem
	seen := map[string]bool{}
	for _, u := range utts {
		s := strings.TrimSpace(u.sentence)
		key := strings.ToLower(s)
		if seen[key] {
			continue
		}
		switch {
		case u.speaker == "agent" && agentCommitRE.MatchString(s):
			items = append(items, ActionItem{Text: s, Owner: "agent"})
			seen[key] = true
		case u.speaker == "agent" && askCustomerRE.MatchString(s):
			items = append(items, ActionItem{Text: s, Owner: "customer"})
			seen[key] = true
		case u.speaker == "customer" && askAgentRE.MatchString(s) && followUpRE.MatchString(s):
			items = append(items, ActionItem{Text: s, Owner: "agent"})
			seen[key] = true
		case u.speaker == "" && (agentCommitRE.MatchString(s) || (askAgentRE.MatchString(s) && followUpRE.MatchString(s))):
			owner := "agent"
			if askCustomerRE.MatchString(s) {
				owner = "customer"
			}
			items = append(items, ActionItem{Text: s, Owner: owner})
			seen[key] = true
		}
	}
	if items == nil {
		items = []ActionItem{}
	}
	return items
}

// --- compliance ------------------------------------------------------------

var (
	cardCandidateRE = regexp.MustCompile(`\b(?:\d[ -]?){13,19}\b`)
	digitsOnlyRE    = regexp.MustCompile(`\D+`)
	ssnRE           = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	emailRE         = regexp.MustCompile(`\b[\w.+-]+@[\w-]+\.[\w.]+\b`)
	profanityRE     = regexp.MustCompile(`(?i)\b(damn|hell|stupid|idiot|useless|crap|shit|bullshit|fuck(?:ing|ed)?|moron)\b`)
	legalRE         = regexp.MustCompile(`(?i)\b(sue|suing|lawyer|attorney|legal action|court|consumer (court|forum)|lawsuit)\b`)
	regulatoryRE    = regexp.MustCompile(`(?i)\b(gdpr|hipaa|pci[- ]?dss|ccpa|rbi|fdcpa|irda|sebi|data protection act)\b`)
	hardshipRE      = regexp.MustCompile(`(?i)\b(can'?t afford|cannot afford|lost my job|no money|medical emergency|in debt)\b`)
	promiseRE       = regexp.MustCompile(`(?i)\b(i (will|'?ll) (refund|process|waive|call you back)|refund (will|would) be|call you back|guarantee)\b`)
)

// luhnValid reports whether digits pass the Luhn checksum, which filters
// random digit strings out of payment-card detection.
func luhnValid(digits string) bool {
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}
	sum, alt := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}

func maskCard(digits string) string {
	if len(digits) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(digits)-4) + digits[len(digits)-4:]
}

func findSentence(utts []utterance, re *regexp.Regexp) string {
	for _, u := range utts {
		if re.MatchString(u.sentence) {
			return u.sentence
		}
	}
	return ""
}

func detectCompliance(text string, utts []utterance) []ComplianceSignal {
	var signals []ComplianceSignal
	add := func(t, sev, ev string) {
		if ev == "" {
			return
		}
		signals = append(signals, ComplianceSignal{Type: t, Severity: sev, Evidence: ev})
	}

	// Payment cards first so their digit runs don't also count as phones.
	for _, cand := range cardCandidateRE.FindAllString(text, -1) {
		digits := digitsOnlyRE.ReplaceAllString(cand, "")
		if luhnValid(digits) {
			add("payment_card_exposed", "critical",
				"Card number spoken/pasted in conversation: "+maskCard(digits))
		}
	}
	if ev := findSentence(utts, ssnRE); ev != "" {
		add("government_id_exposed", "critical", ssnRE.ReplaceAllString(ev, "***-**-****"))
	}
	if ev := findSentence(utts, emailRE); ev != "" {
		add("email_shared", "low", ev)
	}
	if ev := findSentence(utts, profanityRE); ev != "" {
		add("profanity_or_abuse", "high", ev)
	}
	if ev := findSentence(utts, legalRE); ev != "" {
		add("legal_threat", "high", ev)
	}
	if ev := findSentence(utts, regulatoryRE); ev != "" {
		add("regulatory_reference", "medium", ev)
	}
	if ev := findSentence(utts, hardshipRE); ev != "" {
		add("customer_hardship", "medium", ev)
	}
	if ev := findSentence(utts, promiseRE); ev != "" {
		add("agent_commitment", "medium", ev)
	}
	if signals == nil {
		signals = []ComplianceSignal{}
	}
	return signals
}

// --- summary ---------------------------------------------------------------

func summarize(utts []utterance, maxLen int) string {
	var parts []string
	for _, u := range utts {
		if u.speaker == "customer" || u.speaker == "" {
			parts = append(parts, u.sentence)
		}
		if len(parts) == 2 {
			break
		}
	}
	if len(parts) == 0 && len(utts) > 0 {
		parts = append(parts, utts[0].sentence)
	}
	s := strings.Join(parts, ". ")
	if len(s) > maxLen {
		s = s[:maxLen-1] + "…"
	}
	return s
}

func (Rules) Analyze(_ context.Context, transcript string) (*Result, error) {
	start := time.Now()
	utts := splitUtterances(transcript)
	intent, conf := topIntent(scoreIntents(transcript))
	return &Result{
		Intent:            intent,
		IntentConfidence:  conf,
		Summary:           summarize(utts, 280),
		ActionItems:       extractActionItems(utts),
		ComplianceSignals: detectCompliance(transcript, utts),
		Engine:            "rules",
		LatencyMs:         time.Since(start).Milliseconds(),
	}, nil
}
