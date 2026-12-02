package codedflow

import (
	"testing"

	"github.com/shridarpatil/whatomate/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type previewTransferChat struct {
	legendTestChat
	preview *PreviewSink
}

func (c *previewTransferChat) Capturing() bool       { return c.preview != nil }
func (c *previewTransferChat) Preview() *PreviewSink { return c.preview }
func (c *previewTransferChat) SetPreview(p *PreviewSink) {
	c.preview = p
}

func TestTransfer_NoOpsWhenPreviewNeedsMock(t *testing.T) {
	session := &models.ChatbotSession{SessionData: models.JSONB{}, Status: models.SessionStatusActive}
	preview := &PreviewSink{Mock: true, NeedsMock: "get_store", Session: session}
	chat := &previewTransferChat{
		legendTestChat: legendTestChat{session: session},
		preview:        preview,
	}
	// Host is nil on purpose: NeedsMock must return before any host call.
	c := NewConv(nil, chat)

	err := c.Transfer(AgentHandoff)
	require.NoError(t, err)
	assert.True(t, c.Stop)
	assert.False(t, c.Ended)
	assert.Equal(t, models.SessionStatusActive, session.Status)
	assert.Empty(t, preview.Messages)
}
