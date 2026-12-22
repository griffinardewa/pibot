package bot

import (
	"errors"
	"fmt"
	"time"
)

// Status represents the single bot connection state machine (README.md §8).
type Status string

const (
	StatusPending      Status = "pending"
	StatusPairing      Status = "pairing"
	StatusConnected    Status = "connected"
	StatusReconnecting Status = "reconnecting"
	StatusDisconnected Status = "disconnected"
	StatusSuspended    Status = "suspended"
	StatusExpired      Status = "expired"
)

// PowerLevel represents the session power tier (README.md §9.1).
type PowerLevel string

const (
	PowerActive  PowerLevel = "active"
	PowerIdle    PowerLevel = "idle"
	PowerDormant PowerLevel = "dormant"
)

// ErrInvalidTransition is returned when a bot status transition is not permitted.
var ErrInvalidTransition = errors.New("invalid bot status transition")

var allowedTransitions = map[Status]map[Status]bool{
	StatusPending: {
		StatusPairing:   true,
		StatusSuspended: true,
		StatusExpired:   true,
	},
	StatusPairing: {
		StatusConnected:    true,
		StatusDisconnected: true,
		StatusSuspended:    true,
		StatusExpired:      true,
	},
	StatusConnected: {
		StatusReconnecting: true,
		StatusDisconnected: true,
		StatusSuspended:    true,
		StatusExpired:      true,
	},
	StatusReconnecting: {
		StatusConnected:    true,
		StatusDisconnected: true,
		StatusSuspended:    true,
		StatusExpired:      true,
	},
	StatusDisconnected: {
		StatusPairing:      true,
		StatusConnected:    true,
		StatusReconnecting: true,
		StatusSuspended:    true,
		StatusExpired:      true,
	},
	StatusSuspended: {
		StatusDisconnected: true,
		StatusReconnecting: true,
		StatusPairing:      true,
		StatusExpired:      true,
	},
	StatusExpired: {
		StatusDisconnected: true,
		StatusPairing:      true,
	},
}

// ValidateStatus checks whether s is a known bot status.
func ValidateStatus(s Status) bool {
	_, ok := allowedTransitions[s]
	return ok
}

// CanTransition reports whether transitioning from current to next is valid.
func CanTransition(current, next Status) bool {
	if current == next {
		return ValidateStatus(current)
	}
	targets, ok := allowedTransitions[current]
	if !ok {
		return false
	}
	return targets[next]
}

// Transition validates and returns the next status or ErrInvalidTransition.
func Transition(current, next Status) (Status, error) {
	if !CanTransition(current, next) {
		return current, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, current, next)
	}
	return next, nil
}

// EventType identifies versioned bot lifecycle events.
type EventType string

const (
	EventQRCode              EventType = "v1.bot.qr"
	EventPairingCode         EventType = "v1.bot.pairing_code"
	EventStatusChange        EventType = "v1.bot.status"
	EventControlCmd          EventType = "v1.bot.command"
	EventGroupsUpdated       EventType = "v1.bot.groups"
	EventMessageUpdated      EventType = "v1.bot.message"
	EventQueueUpdated        EventType = "v1.bot.queue"
	EventPolicyUpdated       EventType = "v1.bot.policy"
	EventScheduleUpdated     EventType = "v1.bot.schedule"
	EventBroadcastUpdated    EventType = "v1.bot.broadcast"
	EventSubscriptionUpdated EventType = "v1.bot.subscription"
	EventGroupActionUpdated  EventType = "v1.bot.group_action"
)

// Event is the versioned envelope published on the event bus.
type Event struct {
	Version        int       `json:"version"`
	Type           EventType `json:"type"`
	TenantID       string    `json:"tenant_id"`
	BotID          string    `json:"bot_id"`
	Status         Status    `json:"status,omitempty"`
	QRCode         string    `json:"qr_code,omitempty"`
	PairingCode    string    `json:"pairing_code,omitempty"`
	WAJID          string    `json:"wa_jid,omitempty"`
	DeviceJID      string    `json:"device_jid,omitempty"`
	Phone          string    `json:"phone,omitempty"`
	Command        string    `json:"command,omitempty"`
	Reason         string    `json:"reason,omitempty"`
	EventID        string    `json:"event_id,omitempty"`
	ResourceID     string    `json:"resource_id,omitempty"`
	ResourceStatus string    `json:"resource_status,omitempty"`
	Revision       int64     `json:"revision,omitempty"`
	Timestamp      time.Time `json:"timestamp"`
}
