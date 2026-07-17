package handler

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/omnichannel/omni-chan-v2/shared/mediatoken"
)

// MediaHandler validates a short-lived public token, then streams media from
// Main Backend over the internal network. It does not use NATS because Meta
// expects a synchronous HTTP response.
type MediaHandler struct {
	tokens        *mediatoken.Issuer
	backendURL    string
	internalToken string
	httpClient    *http.Client
}

func NewMediaHandler(tokenSecret, backendURL, internalToken string) *MediaHandler {
	return &MediaHandler{
		tokens:        mediatoken.NewIssuer(tokenSecret, 5*time.Minute),
		backendURL:    strings.TrimRight(strings.TrimSpace(backendURL), "/"),
		internalToken: strings.TrimSpace(internalToken),
		httpClient:    &http.Client{Timeout: 2 * time.Minute},
	}
}

func (h *MediaHandler) Serve(c *fiber.Ctx) error {
	token := strings.TrimSpace(c.Params("token"))
	if _, _, err := h.tokens.Parse(token); err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"success": false,
			"message": "invalid or expired media token",
		})
	}
	if h.backendURL == "" || h.internalToken == "" {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"success": false,
			"message": "media proxy is unavailable",
		})
	}

	internalURL := fmt.Sprintf(
		"%s/api/v1/internal/media/%s",
		h.backendURL,
		url.PathEscape(token),
	)
	req, err := http.NewRequestWithContext(c.Context(), http.MethodGet, internalURL, nil)
	if err != nil {
		return c.SendStatus(fiber.StatusInternalServerError)
	}
	req.Header.Set("X-Internal-Token", h.internalToken)

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"success": false,
			"message": "media backend unavailable",
		})
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		status := resp.StatusCode
		if status < 400 || status > 599 {
			status = fiber.StatusBadGateway
		}
		return c.SendStatus(status)
	}

	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Set("Content-Type", contentType)
	c.Set("Cache-Control", "private, no-store")

	size := -1
	if raw := resp.Header.Get("Content-Length"); raw != "" {
		if parsed, parseErr := strconv.ParseInt(raw, 10, 64); parseErr == nil && parsed > 0 {
			size = int(parsed)
		}
	}
	if size > 0 {
		return c.SendStream(resp.Body, size)
	}
	return c.SendStream(resp.Body)
}
