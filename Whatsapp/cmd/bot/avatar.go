package main

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	wabot "pibot/whatsapp/internal/bot"
)

type avatarFunc func(context.Context, string, string) (*wabot.CachedAvatar, bool)

func avatarHandler(token string, get avatarFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		} else {
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			if !net.ParseIP(host).IsLoopback() || r.Header.Get("Origin") != "" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		tid := strings.TrimSpace(r.URL.Query().Get("tenant_id"))
		bid := strings.TrimSpace(r.URL.Query().Get("bot_id"))
		if tid == "" || bid == "" {
			http.Error(w, "missing tenant_id or bot_id", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()

		avatar, ok := get(ctx, tid, bid)
		if !ok || avatar == nil || len(avatar.Data) == 0 {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		etag := `"` + avatar.Hash + `"`
		w.Header().Set("ETag", etag)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, max-age=60, must-revalidate")
		if match := strings.TrimSpace(r.Header.Get("If-None-Match")); match != "" && match == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", avatar.MimeType)
		w.Header().Set("Content-Length", strconv.Itoa(len(avatar.Data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(avatar.Data)
	}
}
