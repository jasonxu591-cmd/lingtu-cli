package create

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jasonxu591-cmd/lingtu-cli/internal/core"
)

func (c *Client) Characters(ctx context.Context, id string) (json.RawMessage, error) {
	path := "/api/characters"
	if id != "" {
		if err := ValidateID(id); err != nil {
			return nil, err
		}
		path += "/" + id
	}
	var result json.RawMessage
	err := c.HTTP.JSON(ctx, "GET", path, nil, &result)
	return result, err
}

func (c *Client) DownloadCharacterMedia(ctx context.Context, characterID, mediaID string) ([]byte, error) {
	return c.privateMedia(ctx, "/api/characters/", characterID, "/media/", mediaID, 20<<20, true)
}

func (c *Client) privateMedia(ctx context.Context, prefix, id, segment, mediaID string, limit int64, audio bool) ([]byte, error) {
	for _, value := range []string{id, mediaID} {
		if err := ValidateID(value); err != nil {
			return nil, err
		}
	}
	data, contentType, err := c.HTTP.Media(ctx, prefix+id+segment+mediaID, limit)
	if err != nil {
		return nil, err
	}
	detected := http.DetectContentType(data)
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
		if detected == contentType {
			return data, nil
		}
	case "audio/mpeg", "audio/mp3", "audio/wav", "audio/x-wav", "audio/mp4", "audio/x-m4a":
		if audio {
			return data, nil
		}
	}
	return nil, core.Fail("invalid_response", "服务返回了不受支持的素材格式")
}
