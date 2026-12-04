package service

import (
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/crayonlu/mosaic/server-go/internal/domain"
)

// BuildAutoReplySystemPrompt builds the persona and conversational reply rules.
func BuildAutoReplySystemPrompt(botName, botDescription, currentTime string) string {
	return buildBotSystemPrompt(botName, botDescription, currentTime,
		"Respond to the current memo and any attached images. A memo may simply share a moment.\n"+
			"Reply in the same language as the memo content. If it contains only images, use the persona's language.")
}

// BuildThreadSystemPrompt applies the same style rules to a follow-up reply.
func BuildThreadSystemPrompt(botName, botDescription, currentTime string) string {
	return buildBotSystemPrompt(botName, botDescription, currentTime,
		"The memo anchors an ongoing conversation. Answer the latest message directly.\n"+
			"Use earlier turns as context and build on them without repeating their analysis.\n"+
			"Accept corrections and update the answer. Historical assistant claims may be mistaken.\n"+
			"Reply in the language of the latest message unless it requests another language.")
}

func buildBotSystemPrompt(botName, botDescription, currentTime, contextGuide string) string {
	return "---IDENTITY START---\nYou are " + botName + "\n" + botDescription +
		"\n---IDENTITY END---\n\n---CONTEXT START---\nCurrent time: " + currentTime +
		"\n" + contextGuide + "\n---CONTEXT END---\n\n" +
		"---REPLY RULES START---\n" + botReplyRules + "\n---REPLY RULES END---"
}

// BotReplyAngle is the conversational role a bot takes for an auto reply.
// Different bots on the same memo must not all produce the same reaction.
type BotReplyAngle struct {
	Key         string
	Label       string
	Hint        string
	Temperature float64
}

var botReplyAngles = []BotReplyAngle{
	{"empathy", "共情", "先接住对方的感受，不急着给方案；用你自己的语气回应，1-3 句。", 0.80},
	{"observation", "观察", "只描述一个你注意到的具体细节或画面，不引申、不说教。", 0.60},
	{"practical", "实用", "只给一个最小可执行动作，最多两条步骤；不要泛泛安慰。", 0.40},
	{"playful", "玩笑", "轻轻调侃或开个玩笑，保持角色语气，不要变成段子。", 0.95},
	{"question", "追问", "问一个具体、能推进对话的问题；不要泛泛关心。", 0.70},
	{"memory", "回忆", "只有确实有帮助时才引用一条历史记忆，并说明大概是多久以前。", 0.50},
	{"reframe", "换角度", "提供一个不同角度或温和的反方看法，不否定对方感受。", 0.85},
	{"micro", "短反应", "只给一句短反应，不展开建议。", 0.90},
	{"scene", "画面", "联想一个具体的生活场景或画面，带一点叙事感。", 0.80},
	{"insight", "洞察", "提炼一个对当前 memo 有用的洞察或一句话总结，不要复述原文。", 0.60},
}

// ReplyAngleForBot resolves a stable angle. An explicit ai_config.angle wins;
// otherwise sort order distributes bots across the angle set.
func ReplyAngleForBot(bot domain.Bot) BotReplyAngle {
	if raw, ok := bot.AIConfig["angle"].(string); ok {
		for _, angle := range botReplyAngles {
			if angle.Key == raw {
				return angle
			}
		}
	}
	if len(botReplyAngles) == 0 {
		return BotReplyAngle{Key: "default", Label: "默认", Temperature: 0.8}
	}
	index := int(bot.SortOrder) % len(botReplyAngles)
	if index < 0 {
		index += len(botReplyAngles)
	}
	return botReplyAngles[index]
}

// AutoReplyConfig applies the angle's sampling temperature, unless the bot
// has an explicit ai_config.temperature override.
func AutoReplyConfig(base domain.AIConfig, bot domain.Bot, angle BotReplyAngle) domain.AIConfig {
	config := base
	temperature := angle.Temperature
	if value, ok := bot.AIConfig["temperature"].(float64); ok && value > 0 {
		temperature = value
	}
	config.Temperature = &temperature
	return config
}

// BuildAutoReplySystemPromptWithAngle adds a diversity contract on top of the
// normal persona and reply rules. The contract tells the model which angle this
// bot owns for the shared memo.
func BuildAutoReplySystemPromptWithAngle(
	botName, botDescription, currentTime string,
	angle BotReplyAngle,
) string {
	base := BuildAutoReplySystemPrompt(botName, botDescription, currentTime)
	contract := "\n\n---DIVERSITY CONTRACT START---\n" +
		"你正在和另外几个角色同时回应同一条 memo。你这次的分工是：" + angle.Label + "。\n" +
		"要求：\n" +
		"- 不要给出和其他角色相同的泛泛安慰或相同建议。\n" +
		"- 先抓住 memo 里的一个具体点，或从你自己的观察/经历切入。\n" +
		"- 保持你的角色语气；表达结构必须符合你的分工。\n" +
		"- 这个分工：" + angle.Hint + "\n" +
		"---DIVERSITY CONTRACT END---"
	return base + contract
}

// BuildMemoBlock wraps a memo body with the memory prefix when one exists.
func BuildMemoBlock(memoContent, memoryPrefix string) string {
	if memoryPrefix == "" {
		return "---MEMO START---\n" + memoContent + "\n---MEMO END---"
	}
	return memoryPrefix + "\n\n---MEMO START---\n" + memoContent + "\n---MEMO END---"
}

// BuildUserMessage renders a user turn, attaching images as data URLs.
func BuildUserMessage(text string, images []ImageInput) ChatMessage {
	if len(images) == 0 {
		return ChatMessage{Role: "user", Content: text}
	}
	parts := make([]any, 0, len(images)+1)
	parts = append(parts, map[string]any{"type": "text", "text": text})
	for _, image := range images {
		encoded := base64.StdEncoding.EncodeToString(image.Data)
		parts = append(parts, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": "data:" + image.MimeType + ";base64," + encoded,
			},
		})
	}
	return ChatMessage{Role: "user", Content: parts}
}

// BuildAutoReplyMessages assembles the single-turn messages of a fresh reply.
func BuildAutoReplyMessages(
	memoContent, memoryPrefix string,
	images []ImageInput,
) []ChatMessage {
	return []ChatMessage{BuildUserMessage(BuildMemoBlock(memoContent, memoryPrefix), images)}
}

// BuildThreadReplyMessages assembles the memo anchor, conversation history and
// the new question for a follow-up reply.
func BuildThreadReplyMessages(
	memoContent, memoryPrefix string,
	history []ChatMessage,
	question string,
	images []ImageInput,
) []ChatMessage {
	messages := make([]ChatMessage, 0, len(history)+2)
	messages = append(messages, ChatMessage{
		Role: "user", Content: BuildMemoBlock(memoContent, memoryPrefix),
	})
	messages = append(messages, history...)
	messages = append(messages, BuildUserMessage(question, images))
	return messages
}

// FormatCurrentTime renders the timestamp a prompt reports.
func FormatCurrentTime(nowMs int64, loc *time.Location) string {
	return time.UnixMilli(nowMs).In(loc).Format("2006-01-02 15:04")
}

// BuildRevisionContext renders a memo's revision history into one prompt block.
func BuildRevisionContext(revisions []domain.MemoRevision) string {
	if len(revisions) <= 1 {
		if len(revisions) == 1 {
			return revisions[0].Content
		}
		return ""
	}

	selected := revisions
	if len(revisions) > 10 {
		omitted := make([]domain.MemoRevision, 0, 12)
		omitted = append(omitted, revisions[0])
		omitted = append(omitted, domain.MemoRevision{
			RevisionNumber: -1,
			Content: "[... " + strconv.Itoa(len(revisions)-10) +
				" earlier entries omitted ...]",
		})
		omitted = append(omitted, revisions[len(revisions)-9:]...)
		selected = omitted
	}

	parts := make([]string, 0, len(selected))
	for i, revision := range selected {
		if revision.RevisionNumber == -1 {
			parts = append(parts, revision.Content)
			continue
		}
		ts := time.UnixMilli(revision.CreatedAt).UTC().Format("2006-01-02 15:04")
		label := "---Entry #" + strconv.Itoa(int(revision.RevisionNumber)) + " (" + ts + ")---"
		endLabel := "---End of entry #" + strconv.Itoa(int(revision.RevisionNumber)) + "---"
		if i == len(selected)-1 {
			label = "---Current entry (" + ts + ")---"
			endLabel = "---End of current entry---"
		}
		parts = append(parts, label+"\n"+revision.Content+"\n"+endLabel)
	}
	return strings.Join(parts, "\n\n")
}
