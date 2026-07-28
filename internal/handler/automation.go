package handler

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
)

// AutomationHandler is the public ingress for Automation API invoke.
// It proxies to backend-service over the private network with X-Internal-Token.
// Backend itself must not be internet-facing.
type AutomationHandler struct {
	backendURL    string
	internalToken string
	httpClient    *http.Client
}

func NewAutomationHandler(backendURL, internalToken string) *AutomationHandler {
	return &AutomationHandler{
		backendURL:    strings.TrimRight(strings.TrimSpace(backendURL), "/"),
		internalToken: strings.TrimSpace(internalToken),
		httpClient:    &http.Client{Timeout: 60 * time.Second},
	}
}

// Invoke proxies POST /api/v1/automation/endpoints/:id → backend internal invoke.
func (h *AutomationHandler) Invoke(c *fiber.Ctx) error {
	if h.backendURL == "" || h.internalToken == "" {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
			"success": false,
			"message": "automation proxy is unavailable",
		})
	}

	endpointID := strings.TrimSpace(c.Params("id"))
	if endpointID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "endpoint id is required",
		})
	}

	authHeader := strings.TrimSpace(c.Get("Authorization"))
	if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"success": false,
			"message": "missing authorization header",
		})
	}

	internalURL := fmt.Sprintf(
		"%s/api/v1/internal/automation/endpoints/%s",
		h.backendURL,
		url.PathEscape(endpointID),
	)
	req, err := http.NewRequestWithContext(
		c.Context(),
		http.MethodPost,
		internalURL,
		bytes.NewReader(c.Body()),
	)
	if err != nil {
		return c.SendStatus(fiber.StatusInternalServerError)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("X-Internal-Token", h.internalToken)
	if ip := c.IP(); ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
	}

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
			"success": false,
			"message": "automation backend unavailable",
		})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return c.SendStatus(fiber.StatusBadGateway)
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	c.Set("Content-Type", contentType)
	return c.Status(resp.StatusCode).Send(body)
}
