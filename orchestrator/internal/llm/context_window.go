package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

const (
	modelCatalogTimeout  = 5 * time.Second
	maxModelCatalogBytes = 8 << 20 // 8 MiB ceiling on public catalog responses
)

// FetchOpenRouterContextLength queries an OpenRouter-compatible public /models
// endpoint and returns the context_length reported for modelName, or 0 if the
// model is absent or reports no positive length.
//
// No credentials, referrer, or operator-identifying headers are sent on this
// request. Callers should treat errors as non-fatal so startup never blocks on
// an unreachable catalog.
func FetchOpenRouterContextLength(ctx context.Context, baseURL, modelName string) (int, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	target := strings.TrimSpace(modelName)
	if base == "" || target == "" {
		return 0, nil
	}

	reqCtx, cancel := context.WithTimeout(ctx, modelCatalogTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return 0, apperr.Wrap(apperr.ModelRequestInvalid, err, "build openrouter model catalog request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "")

	client := &http.Client{Timeout: modelCatalogTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, apperr.Wrap(apperr.ModelUnreachable, err, "fetch openrouter model catalog")
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return 0, apperr.New(apperr.ModelRejected, "openrouter model catalog returned status %d", resp.StatusCode)
	}

	var catalog struct {
		Data []struct {
			ID            string `json:"id"`
			ContextLength int    `json:"context_length"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxModelCatalogBytes)).Decode(&catalog); err != nil {
		return 0, apperr.Wrap(apperr.ModelReplyInvalid, err, "decode openrouter model catalog")
	}

	for _, entry := range catalog.Data {
		if entry.ID == target && entry.ContextLength > 0 {
			return entry.ContextLength, nil
		}
	}
	return 0, nil
}
