package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"
)

const (
	appVersion = "0.1.0"
	appName    = "notifier"
)

var ErrNotFound = errors.New("notifications not found")

type Server struct {
	notifications map[int]Notification
	nextID        int
	logger        *slog.Logger
	senders       map[string]Sender
}

type Sender interface {
	Send(Notification) error
}

type Notification struct {
	ID        int    `json:"id"`
	Recipient string `json:"to"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	Channel   string `json:"channel"`
	IsUrgent  bool   `json:"urgent"`
}

type LoggingSender struct {
	Sender
	logger *slog.Logger
}

type ConsoleSender struct {
	w io.Writer
}

type EmailSender struct {
	w io.Writer
}

type TelegramSender struct{}

func (l LoggingSender) Send(n Notification) error {
	l.logger.Info("sending", "to", n.Recipient, "channel", n.Channel)

	err := l.Sender.Send(n)

	if err != nil {
		l.logger.Error("send failed", "to", n.Recipient, "error", err)
		return err
	}

	l.logger.Info("sent", "to", n.Recipient, "channel", n.Channel)
	return nil
}

func (c ConsoleSender) Send(n Notification) error {
	_, err := fmt.Fprintf(c.w, "[console] to %s | %s\n", n.Recipient, n.Subject)
	return err
}

func NewConsoleSender(w io.Writer) *ConsoleSender {
	if w == nil {
		w = os.Stdout
	}

	return &ConsoleSender{w: w}
}

func (e EmailSender) Send(n Notification) error {
	fmt.Fprintf(e.w, "[email] to %s | %s\n", n.Recipient, n.Subject)
	return nil
}

func NewEmailSender(w io.Writer) *EmailSender {
	if w == nil {
		w = os.Stdout
	}

	return &EmailSender{w: w}
}

func (t TelegramSender) Send(n Notification) error {
	fmt.Printf("[telegram] to %s | %s\n", n.Recipient, n.Subject)
	return nil
}

func (n Notification) String() string {
	return fmt.Sprintf("Notifications{to:%s, subject:%s, channel: %s", n.Recipient, n.Subject, n.Channel)
}

func (n Notification) Format() string {
	return fmt.Sprintf("to: %s | subject: %s | body: %s | channel: %s", n.Recipient, n.Subject, n.Body, n.Channel)
}

func (n Notification) Send() (string, string) {

	message := n.Format()
	status := "queued"

	return message, status
}

func (n Notification) Validate() error {

	const op = "Notification.Validate"

	if n.Recipient == "" {
		return fmt.Errorf("%s: recipient is required", op)
	}

	if n.Channel == "" {
		return fmt.Errorf("%s: channel is required", op)
	}
	return nil
}

func (s *Server) findNotification(id int) (Notification, error) {
	const op = "Server.findNotification"
	n, ok := s.notifications[id]

	if !ok {
		return Notification{}, fmt.Errorf("%s: %w", op, ErrNotFound)
	}

	return n, nil
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte(`{"status: "ok", "version":"` + appVersion + `"}`))
}

func (s *Server) listNotification(w http.ResponseWriter, r *http.Request) {
	var all []Notification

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
		if errors.Is(err, ErrNotFound) {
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

	var n Notification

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

func NewServer(logger *slog.Logger, senders map[string]Sender) (*Server, error) {
	const op = "NewServer"

	if logger == nil {
		return nil, fmt.Errorf("%s: Logger is required", op)
	}

	if len(senders) == 0 {
		return nil, fmt.Errorf("%s: at least one sender is required", op)
	}

	s := &Server{
		notifications: map[int]Notification{},
		logger:        logger,
		senders:       senders,
	}

	return s, nil
}

func main() {

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	senders := map[string]Sender{
		"console":  LoggingSender{Sender: NewConsoleSender(os.Stdout), logger: logger},
		"email":    LoggingSender{Sender: NewEmailSender(os.Stdout), logger: logger},
		"telegram": LoggingSender{Sender: TelegramSender{}, logger: logger},
	}

	s, err := NewServer(logger, senders)

	if err != nil {
		fmt.Fprintf(os.Stderr, "server: %s\n", err)
		os.Exit(1)
	}

	s.nextID++

	s.notifications[s.nextID] = Notification{
		ID: s.nextID, Recipient: "user@gmail.com", Body: "Deploy done 1.2.0!", Subject: "deploy version 1.2.0", Channel: "email",
	}

	s.nextID++

	s.notifications[s.nextID] = Notification{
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
