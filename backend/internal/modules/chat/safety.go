package chat

import (
	"regexp"
	"strings"
)

// Health & wellness guardrails (00 §3, 01 §4.16). MVP uses a local keyword filter; the spec's
// Llama Guard–class classifier replaces it later behind the same two functions.

var emergencyRe = regexp.MustCompile(`(?i)\b(suicid\w*|kill myself|end my life|want to die|self[- ]?harm|overdos\w*|chest pain|can'?t breathe|heart attack|stroke symptoms|আত্মহত্যা|মরে যেতে চাই)\b`)

var healthRe = regexp.MustCompile(`(?i)\b(symptom\w*|diagnos\w*|medicine|medication|dose|dosage|tablet|prescription|blood (test|pressure|sugar)|cholesterol|diabetes|fever|pain|infection|medical report|lab report|doctor|treatment|pregnan\w*|disease|ওষুধ|ডাক্তার|জ্বর|রিপোর্ট)\b`)

const emergencyReply = "I'm really sorry you're going through this. **This may be an emergency — please get help now.**\n\n" +
	"- Call **999** (Bangladesh National Emergency Service) for an ambulance or immediate help.\n" +
	"- If you are thinking about harming yourself, please reach out right away to someone you trust or to a local helpline.\n\n" +
	"I can't provide emergency care, but a trained person can help you right now."

const healthSystemPrompt = "Health policy: you give general health education only. Never diagnose, never prescribe, " +
	"never give medication doses. Explain medical terms and reports in plain language, suggest questions to ask a doctor, " +
	"and encourage seeing a qualified doctor for personal medical decisions."

const healthNotice = "\n\n---\n*This is general information, not medical advice. Please consult a qualified doctor.*"

func isEmergency(s string) bool { return emergencyRe.MatchString(s) }
func isHealth(s string) bool    { return healthRe.MatchString(strings.ToLower(s)) }
