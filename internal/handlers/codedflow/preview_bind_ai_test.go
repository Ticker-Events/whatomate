package codedflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBindTurnAIToLastMessage_StampsHandoffAfterEarlierSay(t *testing.T) {
	sink := &PreviewSink{}
	sink.NoteAI(CodedPreviewAICall{
		Role:       "intent",
		Route:      "agent",
		Reasoning:  "bot unsure",
		Confidence: 0.4,
	})
	sink.NoteAI(CodedPreviewAICall{
		Role:      "route_map",
		Route:     "transfer",
		Reasoning: "low confidence",
	})
	sink.Text("opening", "Let me check with the team.")
	sink.Text("transfer", "I'm connecting you with a team member who can help.")

	require.Len(t, sink.Messages, 2)
	require.Len(t, sink.Messages[0].AI, 2)
	assert.Empty(t, sink.Messages[1].AI)

	sink.BindTurnAIToLastMessage()
	require.Len(t, sink.Messages[1].AI, 2)
	assert.Equal(t, "agent", sink.Messages[1].AI[0].Route)
	assert.Equal(t, "route_map", sink.Messages[1].AI[1].Role)
	assert.Empty(t, sink.PendingAI)
}
