package sender

import (
	"bytes"
	"testing"

	"notifire/internal/notification"
)

func TestConsoleSender(t *testing.T) {
	var buf bytes.Buffer

	sender := NewConsoleSender(&buf)

	n := notification.Notification{
		Recipient: "userTESTFILE@example.com",
		Subject:   "Deploy done!",
		Channel:   "console",
	}

	err := sender.Send(n)

	if err != nil {
		t.Fatalf("Send() error: %s", err)
	}

	got := buf.String()
	want := "[console] to userTESTFILE@example.com | Deploy done!\n"

	if got != want {
		t.Errorf("got: %q, want: %q", got, want)
	}
}
