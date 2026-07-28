package utils

import (
	"context"
	"fmt"
	"net/http"
)

// This file builds requests and inspects responses only — it never dials.
// HTTP execution exists solely in internal/integrations/modelDownload,
// enforced by the network-isolation test.

func NewGetRequest(ctx context.Context, url string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build GET request for %s: %w", url, err)
	}
	return request, nil
}

func EnsureSuccessStatus(response *http.Response) error {
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("unexpected status %s from %s", response.Status, response.Request.URL)
	}
	return nil
}
