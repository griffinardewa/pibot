package bus

import (
	"context"
	"time"

	"pibot/shared/core/bot"
)

// ChannelBotEvents is the versioned pub/sub channel for bot lifecycle and QR events.
const ChannelBotEvents = "pibot.v1.bot.events"

// ChannelBotCommands is the versioned pub/sub channel for control commands sent to whatsapp/.
const ChannelBotCommands = "pibot.v1.bot.commands"

// EventBus publishes and subscribes to versioned bot events and commands.
type EventBus interface {
	PublishEvent(ctx context.Context, evt bot.Event) error
	SubscribeEvents(ctx context.Context) (<-chan bot.Event, func(), error)
	PublishCommand(ctx context.Context, cmd bot.Event) error
	SubscribeCommands(ctx context.Context) (<-chan bot.Event, func(), error)
}

// LeaseManager guarantees that only one whatsapp/ instance runs a given bot_id at a time.
type LeaseManager interface {
	Acquire(ctx context.Context, botID, instanceID string, ttl time.Duration) (token string, ok bool, err error)
	Renew(ctx context.Context, botID, token string, ttl time.Duration) (bool, error)
	Release(ctx context.Context, botID, token string) error
}
