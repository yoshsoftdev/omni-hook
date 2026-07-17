package handler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/omnichannel/omni-chan-v2/shared/mediatoken"
)

func TestMediaHandlerStreamsFromInternalBackend(t *testing.T) {
	const (
		secret        = "media-secret"
		internalToken = "internal-secret"
	)
	issuer := mediatoken.NewIssuer(secret, 5*time.Minute)
	token, _, err := issuer.Mint(uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}

	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Token") != internalToken {
			t.Fatalf("missing internal token")
		}
		if !strings.HasSuffix(r.URL.Path, "/api/v1/internal/media/"+token) {
			t.Fatalf("path=%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", "5")
		_, _ = w.Write([]byte("image"))
	}))
	defer backend.Close()

	app := fiber.New()
	app.Get("/media/:token", NewMediaHandler(secret, backend.URL, internalToken).Serve)
	req := httptest.NewRequest(http.MethodGet, "/media/"+token, nil)
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "image" {
		t.Fatalf("body=%q", body)
	}
	if resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("content-type=%q", resp.Header.Get("Content-Type"))
	}
}

func TestMediaHandlerRejectsInvalidTokenBeforeBackend(t *testing.T) {
	called := false
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()

	app := fiber.New()
	app.Get("/media/:token", NewMediaHandler("secret", backend.URL, "internal").Serve)
	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/media/invalid", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if called {
		t.Fatal("backend must not be called for invalid token")
	}
}
