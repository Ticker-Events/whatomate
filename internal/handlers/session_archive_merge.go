package handlers

import (
	"strings"
	"time"

	"github.com/shridarpatil/whatomate/internal/handlers/codedflow"
	"github.com/shridarpatil/whatomate/internal/models"
)

// mergeSessionArchiveTranscript fills gaps in coded-flow archive turns from the
// full chatbot session log and in-window inbox messages. Archive turns keep
// buttons, AI, and API data; session rows supply any missing lines.
func (a *App) mergeSessionArchiveTranscript(
	session *models.ChatbotSession,
	archiveTurns []codedflow.SessionArchiveTurn,
) []codedflow.SessionArchiveTurn {
	if a == nil || a.DB == nil || session == nil {
		return archiveTurns
	}

	var sessionMsgs []models.ChatbotSessionMessage
	_ = a.DB.Where("session_id = ?", session.ID).
		Order("created_at ASC").
		Find(&sessionMsgs).Error

	merged := mergeArchiveWithSessionLog(archiveTurns, sessionMsgs)
	inbox := a.loadInboxMessagesForSession(session)
	return appendMissingInboxTurns(merged, inbox)
}

func (a *App) loadInboxMessagesForSession(session *models.ChatbotSession) []models.Message {
	if a == nil || a.DB == nil || session == nil {
		return nil
	}
	start := session.StartedAt
	end := time.Now().UTC()
	if session.CompletedAt != nil {
		end = session.CompletedAt.UTC()
	} else {
		var next models.ChatbotSession
		err := a.DB.Where(
			"contact_id = ? AND organization_id = ? AND started_at > ?",
			session.ContactID, session.OrganizationID, session.StartedAt,
		).Order("started_at ASC").First(&next).Error
		if err == nil {
			end = next.StartedAt.UTC()
		}
	}

	var msgs []models.Message
	_ = a.DB.Where(
		"contact_id = ? AND organization_id = ? AND created_at >= ? AND created_at < ?",
		session.ContactID, session.OrganizationID, start, end,
	).Order("created_at ASC").Find(&msgs).Error
	return msgs
}

type archiveSlotKind int

const (
	slotInbound archiveSlotKind = iota
	slotMessage
)

type archiveSlot struct {
	turnIdx int
	kind    archiveSlotKind
	msgIdx  int
	text    string
}

func flattenArchiveSlots(turns []codedflow.SessionArchiveTurn) []archiveSlot {
	out := make([]archiveSlot, 0, len(turns)*2)
	for i, turn := range turns {
		if inbound := archiveInboundText(turn.Inbound); inbound != "" {
			out = append(out, archiveSlot{
				turnIdx: i,
				kind:    slotInbound,
				text:    inbound,
			})
		}
		for j, msg := range turn.Messages {
			content := strings.TrimSpace(msg.Content)
			if content == "" {
				continue
			}
			out = append(out, archiveSlot{
				turnIdx: i,
				kind:    slotMessage,
				msgIdx:  j,
				text:    content,
			})
		}
	}
	return out
}

func archiveInboundText(inbound map[string]any) string {
	if inbound == nil {
		return ""
	}
	text, _ := inbound["text"].(string)
	return strings.TrimSpace(text)
}

// textMatch reports whether archive and session text refer to the same line.
// When one is a prefix of the other, longer is the fuller string to keep.
func textMatch(archive, session string) (ok bool, longer string) {
	a := strings.TrimSpace(archive)
	s := strings.TrimSpace(session)
	if a == "" && s == "" {
		return false, ""
	}
	if a == s {
		return true, s
	}
	if a != "" && strings.HasPrefix(s, a) {
		return true, s
	}
	if s != "" && strings.HasPrefix(a, s) {
		return true, a
	}
	return false, ""
}

func mergeArchiveWithSessionLog(
	archiveTurns []codedflow.SessionArchiveTurn,
	sessionMsgs []models.ChatbotSessionMessage,
) []codedflow.SessionArchiveTurn {
	if len(sessionMsgs) == 0 {
		return archiveTurns
	}

	turns := copyArchiveTurns(archiveTurns)
	slots := flattenArchiveSlots(turns)
	slotUsed := make([]bool, len(slots))
	turnEmitted := make([]bool, len(turns))
	out := make([]codedflow.SessionArchiveTurn, 0, len(sessionMsgs))

	emitTurn := func(idx int) {
		if idx < 0 || idx >= len(turns) || turnEmitted[idx] {
			return
		}
		out = append(out, turns[idx])
		turnEmitted[idx] = true
	}

	for _, row := range sessionMsgs {
		text := strings.TrimSpace(row.Message)
		if text == "" {
			continue
		}
		matched := false
		wantInbound := row.Direction == models.DirectionIncoming
		for si, slot := range slots {
			if slotUsed[si] {
				continue
			}
			if wantInbound && slot.kind != slotInbound {
				continue
			}
			if !wantInbound && slot.kind != slotMessage {
				continue
			}
			ok, longer := textMatch(slot.text, text)
			if !ok {
				continue
			}
			slotUsed[si] = true
			if slot.kind == slotInbound {
				if turns[slot.turnIdx].Inbound == nil {
					turns[slot.turnIdx].Inbound = map[string]any{}
				}
				turns[slot.turnIdx].Inbound["text"] = longer
			} else if slot.msgIdx >= 0 && slot.msgIdx < len(turns[slot.turnIdx].Messages) {
				turns[slot.turnIdx].Messages[slot.msgIdx].Content = longer
			}
			emitTurn(slot.turnIdx)
			matched = true
			break
		}
		if matched {
			continue
		}
		out = append(out, turnFromSessionRow(row))
	}

	// Archive turns that never matched a session row (debug-only, etc.).
	for i := range turns {
		if !turnEmitted[i] {
			out = append(out, turns[i])
		}
	}
	return out
}

func copyArchiveTurns(turns []codedflow.SessionArchiveTurn) []codedflow.SessionArchiveTurn {
	if len(turns) == 0 {
		return nil
	}
	out := make([]codedflow.SessionArchiveTurn, len(turns))
	for i, turn := range turns {
		out[i] = turn
		if turn.Inbound != nil {
			inbound := make(map[string]any, len(turn.Inbound))
			for k, v := range turn.Inbound {
				inbound[k] = v
			}
			out[i].Inbound = inbound
		}
		if turn.Messages != nil {
			msgs := make([]codedflow.CodedPreviewMessage, len(turn.Messages))
			copy(msgs, turn.Messages)
			out[i].Messages = msgs
		}
		if turn.AICalls != nil {
			ai := make([]codedflow.CodedPreviewAICall, len(turn.AICalls))
			copy(ai, turn.AICalls)
			out[i].AICalls = ai
		}
		if turn.APICalls != nil {
			api := make([]codedflow.CodedPreviewAPICall, len(turn.APICalls))
			copy(api, turn.APICalls)
			out[i].APICalls = api
		}
		if turn.Context != nil {
			ctx := make(map[string]any, len(turn.Context))
			for k, v := range turn.Context {
				ctx[k] = v
			}
			out[i].Context = ctx
		}
	}
	return out
}

func turnFromSessionRow(row models.ChatbotSessionMessage) codedflow.SessionArchiveTurn {
	at := row.CreatedAt.UTC().Format(time.RFC3339)
	if row.Direction == models.DirectionIncoming {
		return codedflow.SessionArchiveTurn{
			At: at,
			Inbound: map[string]any{
				"text": strings.TrimSpace(row.Message),
			},
			Messages: []codedflow.CodedPreviewMessage{},
			Step:     strings.TrimSpace(row.StepName),
		}
	}
	return codedflow.SessionArchiveTurn{
		At: at,
		Messages: []codedflow.CodedPreviewMessage{{
			Type:    "bot",
			Content: strings.TrimSpace(row.Message),
			Step:    strings.TrimSpace(row.StepName),
		}},
		Step: strings.TrimSpace(row.StepName),
	}
}

func appendMissingInboxTurns(
	turns []codedflow.SessionArchiveTurn,
	inbox []models.Message,
) []codedflow.SessionArchiveTurn {
	if len(inbox) == 0 {
		return turns
	}
	seen := map[string]bool{}
	for _, turn := range turns {
		if text := archiveInboundText(turn.Inbound); text != "" {
			seen["in:"+text] = true
		}
		for _, msg := range turn.Messages {
			content := strings.TrimSpace(msg.Content)
			if content == "" {
				continue
			}
			seen["out:"+content] = true
		}
	}

	out := append([]codedflow.SessionArchiveTurn(nil), turns...)
	for _, msg := range inbox {
		content := strings.TrimSpace(msg.Content)
		if content == "" {
			continue
		}
		key := "out:" + content
		if msg.Direction == models.DirectionIncoming {
			key = "in:" + content
		}
		if seen[key] {
			continue
		}
		// Skip if any seen key is a prefix/match of this content.
		if inboxTextAlreadySeen(seen, msg.Direction, content) {
			continue
		}
		seen[key] = true
		at := msg.CreatedAt.UTC().Format(time.RFC3339)
		if msg.Direction == models.DirectionIncoming {
			out = append(out, codedflow.SessionArchiveTurn{
				At: at,
				Inbound: map[string]any{
					"text": content,
				},
				Messages: []codedflow.CodedPreviewMessage{},
			})
			continue
		}
		out = append(out, codedflow.SessionArchiveTurn{
			At: at,
			Messages: []codedflow.CodedPreviewMessage{{
				Type:    "bot",
				Content: content,
			}},
		})
	}
	return out
}

func inboxTextAlreadySeen(seen map[string]bool, direction models.Direction, content string) bool {
	prefix := "out:"
	if direction == models.DirectionIncoming {
		prefix = "in:"
	}
	for key := range seen {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		existing := strings.TrimPrefix(key, prefix)
		if ok, _ := textMatch(existing, content); ok {
			return true
		}
	}
	return false
}
