package main

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"notifire/internal/sender"
)

func TestHealthHandler(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	senders := map[string]sender.Sender{"console": &sender.MockSender{}}

	s, err := NewServer(logger, senders)

	if err != nil {
		t.Fatalf("NewServer() error: %s", err)
	}

	r := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()

	s.healthHandler(w, r)

	if w.Code != 200 {
		t.Errorf("status = %d, want 200", w.Code)
	}

	if !strings.Contains(w.Body.String(), "ok") {
		t.Errorf("body = %q, want contains %q", w.Body.String(), "ok")
	}
}

func TestCreateNotifications(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCalls  int
	}{
		{
			name:       "valid request",
			body:       `{"to": "user@example.com", "subject": "Deploy done!", "channel": "email"}`,
			wantStatus: 201,
			wantCalls:  1,
		},
		{
			name:       "empty request",
			body:       `{"to": ", "subject": "Deploy done!", "channel": "email"}`,
			wantStatus: 400,
			wantCalls:  0,
		},
		{
			name:       "unknown channel",
			body:       `{"to": ", "subject": "Deploy done!", "channel": "messandger MAX"}`,
			wantStatus: 400,
			wantCalls:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mock := &sender.MockSender{}
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))

			s, err := NewServer(logger, map[string]sender.Sender{"email": mock})

			if err != nil {
				t.Fatalf("NewServer() error: %s", err)
			}

			r := httptest.NewRequest("POST", "/notifications", strings.NewReader(tt.body))
			w := httptest.NewRecorder()

			s.createNotification(w, r)

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", w.Code, tt.wantStatus)
			}

			if len(mock.Calls) != tt.wantCalls {
				t.Errorf("calls = %d, want %d", len(mock.Calls), tt.wantCalls)
			}

		})
	}
}
