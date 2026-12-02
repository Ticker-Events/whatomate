package handlers

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shridarpatil/whatomate/internal/handlers/codedflow"
	"github.com/shridarpatil/whatomate/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTextMatch(t *testing.T) {
	t.Parallel()

	ok, longer := textMatch("Hello", "Hello")
	assert.True(t, ok)
	assert.Equal(t, "Hello", longer)

	ok, longer = textMatch("Hi", "Hi there, welcome")
	assert.True(t, ok)
	assert.Equal(t, "Hi there, welcome", longer)

	ok, longer = textMatch("Full archive body", "Full")
	assert.True(t, ok)
	assert.Equal(t, "Full archive body", longer)

	ok, _ = textMatch("alpha", "beta")
	assert.False(t, ok)
}

func TestMergeArchiveWithSessionLog_FillsLaterMessages(t *testing.T) {
	t.Parallel()

	archive := []codedflow.SessionArchiveTurn{{
		At: "2026-09-10T12:00:00Z",
		Inbound: map[string]any{
			"text": "hi",
		},
		Messages: []codedflow.CodedPreviewMessage{
			{Type: "bot", Content: "Welcome", Step: "greet"},
			{
				Type:        "bot",
				Content:     "Choose",
				Step:        "menu",
				Interactive: "buttons",
				Buttons: []codedflow.CodedPreviewButton{
					{ID: "buy", Title: "Buy"},
				},
			},
			{Type: "bot", Content: "Pick a collection", Step: "collections"},
		},
		AICalls: []codedflow.CodedPreviewAICall{
			{Role: "intent", Route: "buy"},
		},
		Step: "collections",
	}}

	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	sessionMsgs := []models.ChatbotSessionMessage{
		{Direction: models.DirectionIncoming, Message: "hi", StepName: "keyword_check", BaseModel: models.BaseModel{CreatedAt: base}},
		{Direction: models.DirectionOutgoing, Message: "Welcome", StepName: "greet", BaseModel: models.BaseModel{CreatedAt: base.Add(time.Second)}},
		{Direction: models.DirectionOutgoing, Message: "Choose", StepName: "menu", BaseModel: models.BaseModel{CreatedAt: base.Add(2 * time.Second)}},
		{Direction: models.DirectionOutgoing, Message: "Pick a collection", StepName: "collections", BaseModel: models.BaseModel{CreatedAt: base.Add(3 * time.Second)}},
		{Direction: models.DirectionIncoming, Message: "cakes", StepName: "keyword_check", BaseModel: models.BaseModel{CreatedAt: base.Add(4 * time.Second)}},
		{Direction: models.DirectionOutgoing, Message: "Here are our cakes", StepName: "products", BaseModel: models.BaseModel{CreatedAt: base.Add(5 * time.Second)}},
		{Direction: models.DirectionOutgoing, Message: "Anything else?", StepName: "followup", BaseModel: models.BaseModel{CreatedAt: base.Add(6 * time.Second)}},
	}

	merged := mergeArchiveWithSessionLog(archive, sessionMsgs)
	// hi + 3 opening bots -> archive turn; cakes inbound; cakes bot; follow-up bot.
	require.Len(t, merged, 4)

	assert.Equal(t, "hi", archiveInboundText(merged[0].Inbound))
	require.Len(t, merged[0].Messages, 3)
	assert.Equal(t, "Welcome", merged[0].Messages[0].Content)
	assert.Equal(t, "Choose", merged[0].Messages[1].Content)
	require.Len(t, merged[0].Messages[1].Buttons, 1)
	assert.Equal(t, "buy", merged[0].Messages[1].Buttons[0].ID)
	require.Len(t, merged[0].AICalls, 1)
	assert.Equal(t, "buy", merged[0].AICalls[0].Route)

	assert.Equal(t, "cakes", archiveInboundText(merged[1].Inbound))
	assert.Empty(t, merged[1].Messages)

	require.Len(t, merged[2].Messages, 1)
	assert.Equal(t, "Here are our cakes", merged[2].Messages[0].Content)
	assert.Equal(t, "Anything else?", merged[3].Messages[0].Content)
}

func TestMergeArchiveWithSessionLog_NoDuplicateWhenArchiveComplete(t *testing.T) {
	t.Parallel()

	archive := []codedflow.SessionArchiveTurn{{
		Inbound: map[string]any{"text": "hi"},
		Messages: []codedflow.CodedPreviewMessage{
			{Type: "bot", Content: "Welcome"},
		},
	}}
	sessionMsgs := []models.ChatbotSessionMessage{
		{Direction: models.DirectionIncoming, Message: "hi"},
		{Direction: models.DirectionOutgoing, Message: "Welcome"},
	}
	merged := mergeArchiveWithSessionLog(archive, sessionMsgs)
	require.Len(t, merged, 1)
	require.Len(t, merged[0].Messages, 1)
	assert.Equal(t, "Welcome", merged[0].Messages[0].Content)
}

func TestMergeArchiveWithSessionLog_EnrichesPrefixContent(t *testing.T) {
	t.Parallel()

	archive := []codedflow.SessionArchiveTurn{{
		Messages: []codedflow.CodedPreviewMessage{
			{
				Type:        "bot",
				Content:     "Your cart",
				Interactive: "buttons",
				Buttons:     []codedflow.CodedPreviewButton{{ID: "checkout", Title: "Checkout"}},
			},
		},
	}}
	sessionMsgs := []models.ChatbotSessionMessage{
		{Direction: models.DirectionOutgoing, Message: "Your cart\n\n1x Cake"},
	}
	merged := mergeArchiveWithSessionLog(archive, sessionMsgs)
	require.Len(t, merged, 1)
	assert.Equal(t, "Your cart\n\n1x Cake", merged[0].Messages[0].Content)
	require.Len(t, merged[0].Messages[0].Buttons, 1)
}

func TestAppendMissingInboxTurns_AddsStaffReply(t *testing.T) {
	t.Parallel()

	turns := []codedflow.SessionArchiveTurn{{
		Inbound:  map[string]any{"text": "hi"},
		Messages: []codedflow.CodedPreviewMessage{{Type: "bot", Content: "Welcome"}},
	}}
	staffID := uuid.New()
	inbox := []models.Message{
		{Direction: models.DirectionIncoming, Content: "hi", BaseModel: models.BaseModel{CreatedAt: time.Now()}},
		{Direction: models.DirectionOutgoing, Content: "Welcome", BaseModel: models.BaseModel{CreatedAt: time.Now()}},
		{
			Direction:    models.DirectionOutgoing,
			Content:      "Staff will help you shortly",
			SentByUserID: &staffID,
			BaseModel:    models.BaseModel{CreatedAt: time.Now().Add(time.Minute)},
		},
	}
	merged := appendMissingInboxTurns(turns, inbox)
	require.Len(t, merged, 2)
	assert.Equal(t, "Staff will help you shortly", merged[1].Messages[0].Content)
}
