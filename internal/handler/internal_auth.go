package handler

import (
	"crypto/subtle"

	"github.com/gofiber/fiber/v2"
)

// InternalTokenHeader carries the service-to-service shared secret.
const InternalTokenHeader = "X-Internal-Token"

// RequireInternalToken guards operational endpoints on this internet-facing service.
// Requests without the exact token get 404 so the endpoint is not discoverable.
// An empty configured token denies everything (fail closed).
func RequireInternalToken(token string) fiber.Handler {
	expected := []byte(token)
	return func(c *fiber.Ctx) error {
		got := []byte(c.Get(InternalTokenHeader))
		if len(expected) == 0 || subtle.ConstantTimeCompare(got, expected) != 1 {
			return c.SendStatus(fiber.StatusNotFound)
		}
		return c.Next()
	}
}
