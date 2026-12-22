package bot

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
	"pibot/shared/core/messaging"
)

type messageSender func(context.Context, types.JID, *waE2E.Message, ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)

type commandOutcomeKey struct{}

type commandOutcome struct {
	sent    atomic.Int64
	failed  atomic.Bool
	context messaging.Payload
}

func trackCommandOutcome(ctx context.Context) (context.Context, *commandOutcome) {
	outcome := &commandOutcome{}
	return context.WithValue(ctx, commandOutcomeKey{}, outcome), outcome
}

func markCommandFailed(ctx context.Context) {
	if outcome, ok := ctx.Value(commandOutcomeKey{}).(*commandOutcome); ok {
		outcome.failed.Store(true)
	}
}

func (o *commandOutcome) successful() bool { return o.sent.Load() > 0 && !o.failed.Load() }

// sendMessage is the measured transport entry point for bot replies and automatic messages.
func (s *Service) sendMessage(ctx context.Context, to types.JID, msg *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	var response whatsmeow.SendResponse
	var err error
	if s.messageStore != nil && s.botID != "" {
		response, err = s.enqueueReply(ctx, to, msg, extra...)
	} else {
		response, err = s.sendRaw(ctx, to, msg, extra...)
		if err == nil {
			s.recordMetricOutbound()
		}
	}
	if outcome, ok := ctx.Value(commandOutcomeKey{}).(*commandOutcome); ok {
		if err != nil {
			outcome.failed.Store(true)
		} else {
			outcome.sent.Add(1)
		}
	}
	return response, err
}

func (s *Service) sendRaw(ctx context.Context, to types.JID, msg *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	if s.messageSender != nil {
		return s.messageSender(ctx, to, msg, extra...)
	} else if s.client != nil {
		return s.client.SendMessage(ctx, to, msg, extra...)
	}
	return whatsmeow.SendResponse{}, errors.New("WhatsApp client is unavailable")
}

type replyJobResult struct {
	state       string
	errText     string
	waMessageID string
	updatedAt   time.Time
}

func (s *Service) registerReplyWaiter(jobID string) (chan replyJobResult, func()) {
	ch := make(chan replyJobResult, 1)
	s.replyWaitMu.Lock()
	if s.replyWaiters == nil {
		s.replyWaiters = make(map[string]chan replyJobResult)
	}
	s.replyWaiters[jobID] = ch
	s.replyWaitMu.Unlock()
	cleanup := func() {
		s.replyWaitMu.Lock()
		if cur, ok := s.replyWaiters[jobID]; ok && cur == ch {
			delete(s.replyWaiters, jobID)
		}
		s.replyWaitMu.Unlock()
	}
	return ch, cleanup
}

func (s *Service) notifyReplyJob(jobID, state, errText, waMessageID string, updatedAt time.Time) {
	s.replyWaitMu.Lock()
	ch, ok := s.replyWaiters[jobID]
	if ok {
		delete(s.replyWaiters, jobID)
	}
	s.replyWaitMu.Unlock()
	if ok {
		select {
		case ch <- replyJobResult{state: state, errText: errText, waMessageID: waMessageID, updatedAt: updatedAt}:
		default:
		}
	}
}

// enqueueReply preserves the exact protobuf (including quoted and album messages),
// assigns its delivery ID before transmission, and waits for a real send result via
// an in-process wakeup channel (with a slow fallback poll instead of 100ms busy-polling).
func (s *Service) enqueueReply(ctx context.Context, to types.JID, msg *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	if len(extra) > 1 {
		return whatsmeow.SendResponse{}, errors.New("invalid send options")
	}
	if msg == nil {
		return whatsmeow.SendResponse{}, errors.New("nil WA message")
	}
	encoded, err := proto.Marshal(msg)
	if err != nil {
		return whatsmeow.SendResponse{}, err
	}
	payload := messaging.Payload{Proto: encoded}
	if outcome, ok := ctx.Value(commandOutcomeKey{}).(*commandOutcome); ok {
		payload = outcome.context
		payload.Proto = encoded
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return whatsmeow.SendResponse{}, err
	}
	waID := ""
	if len(extra) == 1 {
		waID = string(extra[0].ID)
	}
	if waID == "" && s.client != nil {
		waID = string(s.client.GenerateMessageID())
	}
	request := messaging.Request{TenantID: s.tenantID, BotID: s.botID, Target: to.String(), Type: "proto", Source: "wa", Body: extractText(msg), Payload: data, Priority: 0, WAMessageID: waID}
	if waID != "" {
		request.IdempotencyKey = "wa:" + waID
	}
	job, err := s.messageStore.Enqueue(ctx, request)
	if err != nil {
		return whatsmeow.SendResponse{}, err
	}
	if job.State == messaging.Sent {
		return whatsmeow.SendResponse{ID: types.MessageID(job.Message.WAMessageID), Timestamp: job.Message.UpdatedAt, Chat: to}, nil
	}
	if job.State == messaging.Failed || job.State == messaging.Unknown || job.State == messaging.Canceled {
		return whatsmeow.SendResponse{}, errors.New("message delivery " + job.State + ": " + job.Message.Error)
	}

	waitCh, cleanup := s.registerReplyWaiter(job.ID)
	defer cleanup()

	waitCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	fallbackTicker := time.NewTicker(1500 * time.Millisecond)
	defer fallbackTicker.Stop()
	for {
		settings, err := s.getCachedQueueSettings(waitCtx)
		if err != nil {
			return whatsmeow.SendResponse{}, err
		}
		if settings.Paused || !s.CanProcessMessages() {
			return whatsmeow.SendResponse{}, errors.New("pesan tersimpan dalam antrean")
		}
		if err = s.ProcessQueuedMessages(waitCtx, 1); err != nil && waitCtx.Err() != nil {
			return whatsmeow.SendResponse{}, waitCtx.Err()
		}
		select {
		case res := <-waitCh:
			if res.state == messaging.Sent {
				return whatsmeow.SendResponse{ID: types.MessageID(res.waMessageID), Timestamp: res.updatedAt, Chat: to}, nil
			}
			if res.state == messaging.Failed || res.state == messaging.Unknown || res.state == messaging.Canceled {
				return whatsmeow.SendResponse{}, errors.New("message delivery " + res.state + ": " + res.errText)
			}
		default:
			job, err = s.messageStore.GetJob(waitCtx, s.tenantID, s.botID, job.ID)
			if err != nil {
				return whatsmeow.SendResponse{}, err
			}
			if job.State == messaging.Sent {
				return whatsmeow.SendResponse{ID: types.MessageID(job.Message.WAMessageID), Timestamp: job.Message.UpdatedAt, Chat: to}, nil
			}
			if job.State == messaging.Failed || job.State == messaging.Unknown || job.State == messaging.Canceled {
				return whatsmeow.SendResponse{}, errors.New("message delivery " + job.State + ": " + job.Message.Error)
			}
		}
		select {
		case <-waitCtx.Done():
			return whatsmeow.SendResponse{}, waitCtx.Err()
		case res := <-waitCh:
			if res.state == messaging.Sent {
				return whatsmeow.SendResponse{ID: types.MessageID(res.waMessageID), Timestamp: res.updatedAt, Chat: to}, nil
			}
			if res.state == messaging.Failed || res.state == messaging.Unknown || res.state == messaging.Canceled {
				return whatsmeow.SendResponse{}, errors.New("message delivery " + res.state + ": " + res.errText)
			}
		case <-fallbackTicker.C:
		}
	}
}
