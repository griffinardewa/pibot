package session

import (
	"context"

	wabot "pibot/whatsapp/internal/bot"
)

// GetBotAvatar returns the compressed in-memory WhatsApp profile photo for a running bot session.
// Nothing is persisted in the database or on disk.
func (m *Manager) GetBotAvatar(ctx context.Context, tenantID, botID string) (*wabot.CachedAvatar, bool) {
	if tenantID == "" || botID == "" {
		return nil, false
	}
	m.mu.RLock()
	ms := m.sessions[botID]
	m.mu.RUnlock()
	if ms == nil || ms.tenantID != tenantID || ms.svc == nil {
		return nil, false
	}
	return ms.svc.GetAvatar(ctx)
}
