package bot

import (
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func unwrapMessage(msg *waE2E.Message) *waE2E.Message {
	for range 4 {
		if msg == nil {
			return nil
		}
		switch {
		case msg.GetEphemeralMessage() != nil:
			msg = msg.GetEphemeralMessage().GetMessage()
		case msg.GetViewOnceMessage() != nil:
			msg = msg.GetViewOnceMessage().GetMessage()
		case msg.GetViewOnceMessageV2() != nil:
			msg = msg.GetViewOnceMessageV2().GetMessage()
		case msg.GetViewOnceMessageV2Extension() != nil:
			msg = msg.GetViewOnceMessageV2Extension().GetMessage()
		case msg.GetDeviceSentMessage() != nil:
			msg = msg.GetDeviceSentMessage().GetMessage()
		case msg.GetDocumentWithCaptionMessage() != nil:
			msg = msg.GetDocumentWithCaptionMessage().GetMessage()
		case msg.GetEditedMessage() != nil:
			msg = msg.GetEditedMessage().GetMessage()
		default:
			return msg
		}
	}
	return msg
}

func extractText(msg *waE2E.Message) string {
	msg = unwrapMessage(msg)
	if msg == nil {
		return ""
	}
	if text := msg.GetConversation(); text != "" {
		return strings.TrimSpace(text)
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		return strings.TrimSpace(ext.GetText())
	}
	if img := msg.GetImageMessage(); img != nil {
		return strings.TrimSpace(img.GetCaption())
	}
	if vid := msg.GetVideoMessage(); vid != nil {
		return strings.TrimSpace(vid.GetCaption())
	}
	if doc := msg.GetDocumentMessage(); doc != nil {
		return strings.TrimSpace(doc.GetCaption())
	}
	return ""
}

func extractImageMessage(msg *waE2E.Message) *waE2E.ImageMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if img := msg.GetImageMessage(); img != nil {
		return img
	}
	if quoted := extractQuotedMessage(msg); quoted != nil {
		return quoted.GetImageMessage()
	}
	return nil
}

func extractStickerMessage(msg *waE2E.Message) *waE2E.StickerMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if sticker := msg.GetStickerMessage(); sticker != nil {
		return sticker
	}
	if quoted := extractQuotedMessage(msg); quoted != nil {
		return quoted.GetStickerMessage()
	}
	return nil
}

func extractVideoMessage(msg *waE2E.Message) *waE2E.VideoMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if vid := msg.GetVideoMessage(); vid != nil {
		return vid
	}
	if quoted := extractQuotedMessage(msg); quoted != nil {
		return quoted.GetVideoMessage()
	}
	return nil
}

func extractAudioMessage(msg *waE2E.Message) *waE2E.AudioMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if aud := msg.GetAudioMessage(); aud != nil {
		return aud
	}
	if quoted := extractQuotedMessage(msg); quoted != nil {
		return quoted.GetAudioMessage()
	}
	return nil
}

func extractAudioDocumentMessage(msg *waE2E.Message) *waE2E.DocumentMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if doc := msg.GetDocumentMessage(); isAudioDocument(doc) {
		return doc
	}
	if quoted := extractQuotedMessage(msg); quoted != nil {
		if doc := quoted.GetDocumentMessage(); isAudioDocument(doc) {
			return doc
		}
	}
	return nil
}

func isAudioDocument(doc *waE2E.DocumentMessage) bool {
	if doc == nil {
		return false
	}
	mime := strings.ToLower(strings.TrimSpace(doc.GetMimetype()))
	if strings.HasPrefix(mime, "audio/") {
		return true
	}
	name := strings.ToLower(strings.TrimSpace(doc.GetFileName()))
	for _, ext := range []string{".mp3", ".m4a", ".ogg", ".opus", ".wav", ".aac", ".flac"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func extractQuotedMessage(msg *waE2E.Message) *waE2E.Message {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil {
		return unwrapMessage(ext.GetContextInfo().GetQuotedMessage())
	}
	return nil
}

func quoteContext(evt *events.Message) *waE2E.ContextInfo {
	return &waE2E.ContextInfo{
		StanzaID:      proto.String(evt.Info.ID),
		Participant:   proto.String(evt.Info.Sender.ToNonAD().String()),
		QuotedMessage: evt.Message,
	}
}

func buildTextReply(text string, qctx *waE2E.ContextInfo) *waE2E.Message {
	return &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text:        proto.String(text),
			ContextInfo: qctx,
		},
	}
}
