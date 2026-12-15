package service

import (
	"strings"
	"testing"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

func TestBotPromptsUseSocialRules(t *testing.T) {
	auto := BuildAutoReplySystemPrompt("TestBot", "A relaxed fictional test persona.", "2030-01-02 09:00")
	for _, want := range []string{
		"You are TestBot", "A relaxed fictional test persona.", "2030-01-02 09:00",
		momentsCommentRules, "WeChat Moments", "comment section", "Do not summarize", "information", "30 characters",
	} {
		if !strings.Contains(auto, want) {
			t.Errorf("moments prompt missing %q", want)
		}
	}
	thread := BuildThreadSystemPrompt("TestBot", "A relaxed fictional test persona.", "2030-01-02 09:00")
	for _, want := range []string{threadChatRules, "texting", "1-2", "Do not summarize"} {
		if !strings.Contains(thread, want) {
			t.Errorf("thread prompt missing %q", want)
		}
	}
	if strings.Contains(auto, "---THINKING GUIDE START---") {
		t.Error("prompt still requests an internal narrative")
	}
}

func TestBotReplyRulesContainNoDemonstrationTurns(t *testing.T) {
	for _, marker := range []string{"对方：", "可回应：", "示范回应", "examples below", "Example:", "User:", "Assistant:"} {
		if strings.Contains(botReplyRules, marker) {
			t.Errorf("shared rules contain a demonstration marker %q", marker)
		}
	}
}

func TestBotPromptsMatchConversationMode(t *testing.T) {
	auto := BuildAutoReplySystemPrompt("Muse", "calm", "now")
	if !strings.Contains(auto, "same language as the memo content") ||
		!strings.Contains(auto, "only images, use the persona's language") {
		t.Error("auto reply must handle text and image-only language selection")
	}
	thread := BuildThreadSystemPrompt("Muse", "calm", "now")
	for _, want := range []string{
		"Answer the latest message directly", "without repeating their analysis",
		"Accept corrections", "Historical assistant claims may be mistaken",
		"language of the latest message",
	} {
		if !strings.Contains(thread, want) {
			t.Errorf("thread prompt missing %q", want)
		}
	}
}

func TestThreadReplyMessagesPreserveLatestTurnAndImages(t *testing.T) {
	history := []ChatMessage{
		{Role: "assistant", Content: "Earlier answer"},
		{Role: "user", Content: "Correction"},
		{Role: "assistant", Content: "Corrected answer"},
	}
	images := []ImageInput{{MimeType: "image/png", Data: []byte("image")}}
	messages := BuildThreadReplyMessages("memo", "memory", history, "最新追问", images)
	if len(messages) != 5 {
		t.Fatalf("messages = %d, want 5", len(messages))
	}
	if messages[0].Content != BuildMemoBlock("memo", "memory") {
		t.Error("memo anchor and memory were changed")
	}
	for i, message := range history {
		if messages[i+1] != message {
			t.Errorf("history turn %d changed", i)
		}
	}
	parts, ok := messages[4].Content.([]any)
	if !ok || len(parts) != 2 || messages[4].Role != "user" {
		t.Fatalf("latest multimodal turn = %#v", messages[4])
	}
	if parts[0].(map[string]any)["text"] != "最新追问" {
		t.Error("latest question was lost")
	}
}

func TestBotReplyRulesDoNotAlterStructuredGenerationPrompts(t *testing.T) {
	prompts := []string{BuildDiarySystemPrompt(), BuildClipSystemPrompt("text")}
	for _, prompt := range prompts {
		if strings.Contains(prompt, botReplyRules) {
			t.Error("conversational rules leaked into structured output")
		}
	}
}

func TestReplyAnglesAreDistinct(t *testing.T) {
	seen := map[string]bool{}
	prompts := map[string]bool{}
	for order := 0; order < 10; order++ {
		bot := domain.Bot{Name: "Bot", Description: "persona", SortOrder: int32(order)}
		angle := ReplyAngleForBot(bot)
		if seen[angle.Key] {
			t.Fatalf("angle %q reused for sort order %d", angle.Key, order)
		}
		seen[angle.Key] = true
		prompt := BuildAutoReplySystemPromptWithAngle("Bot", "persona", "now", angle)
		if !strings.Contains(prompt, "---DIVERSITY CONTRACT START---") ||
			!strings.Contains(prompt, angle.Label) {
			t.Fatalf("prompt for %q missing diversity contract", angle.Key)
		}
		prompts[prompt] = true
	}
	if len(prompts) != 10 {
		t.Fatalf("generated %d distinct prompts, want 10", len(prompts))
	}
}

func TestReplyAngleOverrideFromAIConfig(t *testing.T) {
	bot := domain.Bot{
		Name: "Bot", Description: "persona", SortOrder: 0,
		AIConfig: map[string]any{"angle": "tease"},
	}
	if got := ReplyAngleForBot(bot).Key; got != "tease" {
		t.Fatalf("angle = %q, want tease", got)
	}
}

func TestAutoReplyConfigUsesAngleTemperatureAndOverride(t *testing.T) {
	base := domain.AIConfig{Model: "m"}
	bot := domain.Bot{SortOrder: 0}
	angle := ReplyAngleForBot(bot)
	got := AutoReplyConfig(base, bot, angle)
	if got.Temperature == nil || *got.Temperature != angle.Temperature {
		t.Fatalf("temperature = %v, want %v", got.Temperature, angle.Temperature)
	}
	overridden := domain.Bot{SortOrder: 0, AIConfig: map[string]any{"temperature": 0.2}}
	got = AutoReplyConfig(base, overridden, angle)
	if got.Temperature == nil || *got.Temperature != 0.2 {
		t.Fatalf("override temperature = %v, want 0.2", got.Temperature)
	}
}
