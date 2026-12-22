package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"pibot/shared/ui"
)

// IncomingMessage is a normalized Telegram text message or inline button callback.
type IncomingMessage struct {
	UpdateID   int64
	ChatID     int64
	UserID     int64
	MessageID  int64
	Username   string
	Text       string
	CallbackID string
	IsCallback bool
}

// Client is a thin anti-corruption adapter over the Telegram Bot HTTP API.
type Client struct {
	baseURL         string
	pollClient      *http.Client
	apiClient       *http.Client
	lastPollSuccess atomic.Int64
}

const maxDispatchWorkers = 8

// NewClient creates a Telegram Bot API client with separate tuned HTTP clients for long-polling and API writes.
func NewClient(token string) *Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &Client{
		baseURL: "https://api.telegram.org/bot" + token,
		pollClient: &http.Client{
			Transport: transport,
			Timeout:   35 * time.Second,
		},
		apiClient: &http.Client{
			Transport: transport,
			Timeout:   10 * time.Second,
		},
	}
}

// Poll starts long polling and forwards incoming text messages to fn until ctx is cancelled.
func (c *Client) Poll(ctx context.Context, fn func(context.Context, IncomingMessage)) error {
	var offset int64
	firstPoll := true
	backoff := 500 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		pollTimeout := 25
		if firstPoll {
			pollTimeout = 0
		}
		updates, err := c.getUpdates(ctx, offset, pollTimeout)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			wait := backoff + time.Duration(rand.IntN(250))*time.Millisecond
			var tgErr *tgAPIError
			if errors.As(err, &tgErr) && tgErr.RetryAfter > 0 {
				wait = time.Duration(tgErr.RetryAfter)*time.Second + time.Duration(rand.IntN(500))*time.Millisecond
			}
			backoff = min(backoff*2, 30*time.Second)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(wait):
			}
			continue
		}
		backoff = 500 * time.Millisecond
		firstPoll = false
		c.lastPollSuccess.Store(time.Now().Unix())

		messages := make([]IncomingMessage, 0, len(updates))
		for _, u := range updates {
			if u.UpdateID < offset {
				continue
			}
			offset = u.UpdateID + 1
			if u.CallbackQuery != nil && u.CallbackQuery.From != nil && u.CallbackQuery.Data != "" {
				var chatID, msgID int64
				if u.CallbackQuery.Message != nil {
					chatID = u.CallbackQuery.Message.Chat.ID
					msgID = u.CallbackQuery.Message.MessageID
				}
				messages = append(messages, IncomingMessage{
					UpdateID:   u.UpdateID,
					ChatID:     chatID,
					UserID:     u.CallbackQuery.From.ID,
					MessageID:  msgID,
					Username:   u.CallbackQuery.From.Username,
					Text:       u.CallbackQuery.Data,
					CallbackID: u.CallbackQuery.ID,
					IsCallback: true,
				})
				continue
			}
			if u.Message == nil || u.Message.Text == "" || u.Message.From == nil {
				continue
			}
			messages = append(messages, IncomingMessage{
				UpdateID: u.UpdateID,
				ChatID:   u.Message.Chat.ID,
				UserID:   u.Message.From.ID,
				Username: u.Message.From.Username,
				Text:     u.Message.Text,
			})
		}
		// Complete this batch before acknowledging it in the next getUpdates request.
		dispatchBatch(ctx, messages, fn)
	}
}

// Execute independent users concurrently while preserving command order for each user.
// This is important for commands such as /use and /confirm that depend on earlier commands.
func dispatchBatch(ctx context.Context, messages []IncomingMessage, fn func(context.Context, IncomingMessage)) {
	if len(messages) == 0 {
		return
	}
	groups := make(map[int64][]IncomingMessage)
	for _, msg := range messages {
		groups[msg.UserID] = append(groups[msg.UserID], msg)
	}
	if len(groups) == 1 {
		for _, msg := range messages {
			if ctx.Err() != nil {
				return
			}
			msgCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			fn(msgCtx, msg)
			cancel()
		}
		return
	}
	jobs := make(chan []IncomingMessage, len(groups))
	for _, group := range groups {
		jobs <- group
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(maxDispatchWorkers, len(groups)) {
		wg.Go(func() {
			for group := range jobs {
				for _, msg := range group {
					if ctx.Err() != nil {
						return
					}
					msgCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
					fn(msgCtx, msg)
					cancel()
				}
			}
		})
	}
	wg.Wait()
}

// Healthy reports whether Telegram accepted a long-poll request recently.
func (c *Client) Healthy() bool {
	last := c.lastPollSuccess.Load()
	return last > 0 && time.Since(time.Unix(last, 0)) < 75*time.Second
}

// BotCommand describes a command entry shown in Telegram's bottom-left Menu button.
type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// SetMyCommands registers the command list for Telegram's bottom-left Menu button.
func (c *Client) SetMyCommands(ctx context.Context, commands []BotCommand) error {
	payload, _ := json.Marshal(map[string]any{
		"commands": commands,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/setMyCommands", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.apiClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram setMyCommands HTTP %d", resp.StatusCode)
	}
	return nil
}

// SendMessage sends a markdown text message to a Telegram chat, falling back to plain text if Telegram rejects Markdown parsing.
func (c *Client) SendMessage(ctx context.Context, chatID int64, text string) error {
	status, err := c.postSendMessage(ctx, map[string]any{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "Markdown",
	})
	if err != nil {
		return err
	}
	if status == http.StatusBadRequest {
		status, err = c.postSendMessage(ctx, map[string]any{
			"chat_id": chatID,
			"text":    text,
		})
		if err != nil {
			return err
		}
	}
	if status >= 300 {
		return fmt.Errorf("telegram sendMessage HTTP %d", status)
	}
	return nil
}

// SendMessageWithButtons sends a markdown message with an inline keyboard, falling back to plain text on Markdown 400.
func (c *Client) SendMessageWithButtons(ctx context.Context, chatID int64, text string, rows [][]ui.InlineButton) error {
	body := map[string]any{
		"chat_id":    chatID,
		"text":       text,
		"parse_mode": "Markdown",
	}
	if len(rows) > 0 {
		body["reply_markup"] = map[string]any{"inline_keyboard": rows}
	}
	status, err := c.postSendMessage(ctx, body)
	if err != nil {
		return err
	}
	if status == http.StatusBadRequest {
		delete(body, "parse_mode")
		status, err = c.postSendMessage(ctx, body)
		if err != nil {
			return err
		}
	}
	if status >= 300 {
		return fmt.Errorf("telegram sendMessage HTTP %d", status)
	}
	return nil
}

// EditMessageWithButtons edits an existing message's text and inline keyboard in place.
func (c *Client) EditMessageWithButtons(ctx context.Context, chatID, messageID int64, text string, rows [][]ui.InlineButton) error {
	body := map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
		"text":       text,
		"parse_mode": "Markdown",
	}
	if len(rows) > 0 {
		body["reply_markup"] = map[string]any{"inline_keyboard": rows}
	} else {
		body["reply_markup"] = map[string]any{"inline_keyboard": [][]ui.InlineButton{}}
	}
	status, err := c.postJSON(ctx, "/editMessageText", body)
	if err != nil {
		return err
	}
	if status == http.StatusBadRequest {
		delete(body, "parse_mode")
		status, err = c.postJSON(ctx, "/editMessageText", body)
		if err != nil {
			return err
		}
	}
	if status >= 300 {
		return fmt.Errorf("telegram editMessageText HTTP %d", status)
	}
	return nil
}

// AnswerCallback acknowledges an inline button tap so Telegram stops the loading spinner.
func (c *Client) AnswerCallback(ctx context.Context, callbackID, text string) error {
	if callbackID == "" {
		return nil
	}
	body := map[string]any{
		"callback_query_id": callbackID,
	}
	if text != "" {
		body["text"] = text
	}
	status, err := c.postJSON(ctx, "/answerCallbackQuery", body)
	if err != nil {
		return err
	}
	if status >= 300 {
		return fmt.Errorf("telegram answerCallbackQuery HTTP %d", status)
	}
	return nil
}

func (c *Client) postSendMessage(ctx context.Context, body map[string]any) (int, error) {
	return c.postJSON(ctx, "/sendMessage", body)
}

func (c *Client) postJSON(ctx context.Context, path string, body map[string]any) (int, error) {
	payload, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.apiClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

// SendPhoto sends a PNG image with caption to a Telegram chat.
func (c *Client) SendPhoto(ctx context.Context, chatID int64, pngBytes []byte, caption string) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", fmt.Sprintf("%d", chatID))
	if caption != "" {
		_ = w.WriteField("caption", caption)
	}
	part, err := w.CreateFormFile("photo", "qr.png")
	if err != nil {
		return err
	}
	if _, err := part.Write(pngBytes); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/sendPhoto", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.apiClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("telegram sendPhoto HTTP %d", resp.StatusCode)
	}
	return nil
}

type tgAPIError struct {
	ErrorCode   int    `json:"error_code"`
	Description string `json:"description"`
	RetryAfter  int    `json:"-"`
}

func (e *tgAPIError) Error() string {
	return fmt.Sprintf("telegram API %d: %s", e.ErrorCode, e.Description)
}

type tgUpdatesResponse struct {
	OK          bool       `json:"ok"`
	Result      []tgUpdate `json:"result"`
	ErrorCode   int        `json:"error_code"`
	Description string     `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

type tgUpdate struct {
	UpdateID      int64            `json:"update_id"`
	Message       *tgMessage       `json:"message"`
	CallbackQuery *tgCallbackQuery `json:"callback_query"`
}

type tgCallbackQuery struct {
	ID   string `json:"id"`
	From *struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"from"`
	Message *struct {
		MessageID int64 `json:"message_id"`
		Chat      struct {
			ID int64 `json:"id"`
		} `json:"chat"`
	} `json:"message"`
	Data string `json:"data"`
}

type tgMessage struct {
	Chat struct {
		ID int64 `json:"id"`
	} `json:"chat"`
	From *struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	} `json:"from"`
	Text string `json:"text"`
}

func (c *Client) getUpdates(ctx context.Context, offset int64, timeoutSec int) ([]tgUpdate, error) {
	url := fmt.Sprintf("%s/getUpdates?timeout=%d&offset=%d&allowed_updates=%%5B%%22message%%22,%%22callback_query%%22%%5D", c.baseURL, timeoutSec, offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.pollClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
	var decoded tgUpdatesResponse
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("telegram getUpdates HTTP %d", resp.StatusCode)
		}
		return nil, err
	}
	if !decoded.OK || resp.StatusCode >= 300 {
		code := decoded.ErrorCode
		if code == 0 {
			code = resp.StatusCode
		}
		return nil, &tgAPIError{
			ErrorCode:   code,
			Description: decoded.Description,
			RetryAfter:  decoded.Parameters.RetryAfter,
		}
	}
	return decoded.Result, nil
}
