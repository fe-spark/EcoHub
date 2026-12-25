package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"server/internal/utils"
)

const defaultHTTPTimeout = 8 * time.Second

func newHTTPClient(proxyEnabled bool, proxyURL string, targetURL string, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	targetProxy := ""
	if proxyEnabled && !utils.IsPrivateOrLocalURL(targetURL) {
		targetProxy = strings.TrimSpace(proxyURL)
	}
	return &http.Client{
		Transport: utils.GetOrCreateDirectOrProxyTransport(targetProxy),
		Timeout:   timeout,
	}
}

func postJSON(
	ctx context.Context,
	proxyEnabled bool,
	proxyURL string,
	timeout time.Duration,
	endpoint string,
	headers map[string]string,
	payload any,
) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}

	resp, err := newHTTPClient(proxyEnabled, proxyURL, endpoint, timeout).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(snippet))
		if msg == "" {
			return fmt.Errorf("upstream status %d", resp.StatusCode)
		}
		return fmt.Errorf("upstream status %d: %s", resp.StatusCode, msg)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}
