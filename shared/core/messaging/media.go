package messaging

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"pibot/shared/core/tenant"
)

const MaxMediaBytes = 25 * 1024 * 1024

type Asset struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	MIME     string `json:"mimeType"`
	Bytes    []byte `json:"-"`
}

func (s *Store) SaveMedia(ctx context.Context, tenantID, botID, filename, mime string, data []byte) (Asset, error) {
	if s == nil {
		return Asset{}, ErrUnavailable
	}
	filename = filepath.Base(strings.TrimSpace(filename))
	mime = strings.TrimSpace(mime)
	if filename == "" || filename == "." || len(filename) > 255 || mime == "" || len(mime) > 120 || len(data) == 0 || len(data) > MaxMediaBytes {
		return Asset{}, ErrInvalid
	}
	asset := Asset{ID: randomID(), Filename: filename, MIME: mime, Bytes: data}
	tag, err := s.pool.Exec(ctx, `INSERT INTO bot_media_assets(id,tenant_id,bot_id,filename,mime_type,content) SELECT $3,tenant_id,id,$4,$5,$6 FROM bots WHERE tenant_id=$1 AND id=$2`, tenantID, botID, asset.ID, filename, mime, data)
	if err != nil {
		return Asset{}, err
	}
	if tag.RowsAffected() != 1 {
		return Asset{}, tenant.ErrNotFound
	}
	return asset, nil
}

func (s *Store) GetMedia(ctx context.Context, tenantID, botID, id string) (Asset, error) {
	if s == nil {
		return Asset{}, ErrUnavailable
	}
	var asset Asset
	err := s.pool.QueryRow(ctx, `SELECT id,filename,mime_type,content FROM bot_media_assets a WHERE tenant_id=$1 AND bot_id=$2 AND id=$3 AND (expires_at>NOW() OR EXISTS(SELECT 1 FROM bot_jobs j WHERE j.media_id=a.id AND j.state IN ('queued','retrying','sending')) OR EXISTS(SELECT 1 FROM group_auto_replies n WHERE n.media_id=a.id AND n.bot_id=a.bot_id))`, tenantID, botID, id).Scan(&asset.ID, &asset.Filename, &asset.MIME, &asset.Bytes)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tenant.ErrNotFound
	}
	return asset, err
}

func (s *Store) PruneExpiredMedia(ctx context.Context) error {
	if s == nil {
		return ErrUnavailable
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM bot_media_assets a WHERE expires_at<=NOW() AND NOT EXISTS(SELECT 1 FROM bot_jobs j WHERE j.media_id=a.id AND j.state IN ('queued','retrying','sending')) AND NOT EXISTS(SELECT 1 FROM group_auto_replies n WHERE n.media_id=a.id AND n.bot_id=a.bot_id)`)
	return err
}
