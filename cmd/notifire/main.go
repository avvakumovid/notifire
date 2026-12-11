package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"

	"notifire/internal/notification"
	"notifire/internal/sender"
)

const (
	appVersion = "0.1.0"
	appName    = "notifier"
)

type Server struct {
	notifications map[int]notification.Notification
	nextID        int
	logger        *slog.Logger
	senders       map[string]sender.Sender
}

func (s *Server) findNotification(id int) (notification.Notification, error) {
	const op = "Server.findNotification"
	n, ok := s.notifications[id]

	if !ok {
		return notification.Notification{}, fmt.Errorf("%s: %w", op, notification.ErrNotFound)
	}

	return n, nil
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte(`{"status: "ok", "version":"` + appVersion + `"}`))
}

func (s *Server) listNotification(w http.ResponseWriter, r *http.Request) {
	var all []notification.Notification

	for _, n := range s.notifications {
		all = append(all, n)
	}

	js, err := json.Marshal(all)

	if err != nil {
		s.logger.Error("marshal error:", "error", err.Error())
		return
	}

	w.Header().Set("Content-type", "aplication/json")
	w.Write(js)
}

func (s *Server) getNotification(w http.ResponseWriter, r *http.Request) {

	const op = "Server.getNotification "

	idStr := r.PathValue("id")

	id, err := strconv.Atoi(idStr)

	if err != nil {
		http.Error(w, fmt.Sprintf("%s: %v", op, "invalid id"), http.StatusBadRequest)
		return
	}

	n, err := s.findNotification(id)

	if err != nil {
		if errors.Is(err, notification.ErrNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(n)

}

func (s *Server) createNotification(w http.ResponseWriter, r *http.Request) {

	const op = "Server.createNotification"

	var n notification.Notification

	err := json.NewDecoder(r.Body).Decode(&n)

	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error": "invalid JSON"}`))
		return
	}

	err = n.Validate()

	if err != nil {
		err = fmt.Errorf("%s: %w", op, err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	sender, ok := s.senders[n.Channel]

	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error": "invalid channel"}`))
		return
	}

	s.nextID++
	n.ID = s.nextID
	s.notifications[n.ID] = n

	err = sender.Send(n)

	if err != nil {
		s.logger.Error("Send failed", "error", err, "channel", n.Channel)
	}

	switch n.Channel {
	case "email":
		s.logger.Info("notification sent", "id", n.ID, "note", "check spam folder")
	case "telegram":
		s.logger.Info("notification sent", "id", n.ID, "note", "bot API used")
	default:
		s.logger.Info("notification sent", "id", n.ID)

	}

	js, err := json.Marshal(n)

	if err != nil {
		s.logger.Error("marshal error:", "error", err)
		return
	}

	w.Header().Set("Content-type", "aplication/json")
	w.WriteHeader(http.StatusCreated)
	w.Write(js)
}

func (s *Server) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		fmt.Println(r.Method, r.URL.Path, time.Since(start))
		next.ServeHTTP(w, r)
		s.logger.Info("request completed", "method", r.Method, "path", r.URL.Path, "duration", time.Since(start))
	})
}

func contentType(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-type", "application/json")
		next.ServeHTTP(w, r)
	})
}

func NewServer(logger *slog.Logger, senders map[string]sender.Sender) (*Server, error) {
	const op = "NewServer"

	if logger == nil {
		return nil, fmt.Errorf("%s: Logger is required", op)
	}

	if len(senders) == 0 {
		return nil, fmt.Errorf("%s: at least one sender is required", op)
	}

	s := &Server{
		notifications: map[int]notification.Notification{},
		logger:        logger,
		senders:       senders,
	}

	return s, nil
}

func main() {

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	senders := map[string]sender.Sender{
		"console":  sender.LoggingSender{Sender: sender.NewConsoleSender(os.Stdout), Logger: logger},
		"email":    sender.LoggingSender{Sender: sender.NewEmailSender(os.Stdout), Logger: logger},
		"telegram": sender.LoggingSender{Sender: sender.TelegramSender{}, Logger: logger},
	}

	s, err := NewServer(logger, senders)

	if err != nil {
		fmt.Fprintf(os.Stderr, "server: %s\n", err)
		os.Exit(1)
	}

	s.nextID++

	s.notifications[s.nextID] = notification.Notification{
		ID: s.nextID, Recipient: "user@gmail.com", Body: "Deploy done 1.2.0!", Subject: "deploy version 1.2.0", Channel: "email",
	}

	s.nextID++

	s.notifications[s.nextID] = notification.Notification{
		ID: s.nextID, Recipient: "user2@gmail.com", Body: "Deploy done 1.2.1!", Subject: "deploy version 1.2.1", Channel: "telegram",
	}

	fmt.Printf("loaded %d notifications\n", len(s.notifications))

	for id, n := range s.notifications {
		fmt.Printf(" %d. to: %s | subject: %s\n", id, n.Recipient, n.Subject)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/health", s.healthHandler)
	mux.HandleFunc("GET /api/notifications", s.listNotification)
	mux.HandleFunc("GET /api/notifications/{id}", s.getNotification)
	mux.HandleFunc("POST /api/notifications", s.createNotification)

	logger.Info("starting server", "addr", ":8080")
	http.ListenAndServe(":8080", s.logRequest(contentType(mux)))

}
