package commands

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	idpkg "github.com/fluffyTighnari/levier/internal/platform/id"
)

func envOr(name, fallback string) string {
	if value := envValue(name); value != "" {
		return value
	}
	return fallback
}

func serverBase(value string) string {
	return strings.TrimRight(value, "/")
}

func httpGet(ctx context.Context, client *http.Client, url, token string) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Request-ID", idpkg.New())
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCLIResponseBytes+1))
	if err != nil {
		return response.StatusCode, nil, fmt.Errorf("read response: %w", err)
	}
	if len(body) > maxCLIResponseBytes {
		return response.StatusCode, nil, fmt.Errorf("response exceeded %d bytes", maxCLIResponseBytes)
	}
	return response.StatusCode, body, nil
}
