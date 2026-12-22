package httpapi

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"pibot/shared/core/settings"
)

type publicArticle struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func publicPlatformHandler(mgr *settings.Manager, pool *pgxpool.Pool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snapshot := mgr.Snapshot()
		maintenance, message := mgr.IsMaintenance("website")
		articles := []publicArticle{}
		if pool != nil && r.URL.Query().Get("content") == "1" {
			rows, err := pool.Query(r.Context(), `SELECT id,type,title,body_md FROM cms_articles WHERE published ORDER BY updated_at DESC LIMIT 100`)
			if err != nil {
				writeError(w, http.StatusServiceUnavailable, "content_unavailable", "Konten belum tersedia.")
				return
			}
			defer rows.Close()
			for rows.Next() {
				var a publicArticle
				if err = rows.Scan(&a.ID, &a.Type, &a.Title, &a.Body); err != nil {
					writeError(w, http.StatusServiceUnavailable, "content_unavailable", "Konten belum tersedia.")
					return
				}
				articles = append(articles, a)
			}
			if rows.Err() != nil {
				writeError(w, http.StatusServiceUnavailable, "content_unavailable", "Konten belum tersedia.")
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"maintenance": maintenance, "message": message, "banner": snapshot.Templates.BannerWebsite, "registration_open": !snapshot.Access.DisableRegistration, "bot_creation_open": !snapshot.Access.DisableBotCreation, "pairing_open": !snapshot.Access.DisablePairing, "loaded_at": snapshot.LoadedAt, "articles": articles})
	}
}
