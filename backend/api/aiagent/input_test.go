package aiagent

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/hansjlachmann/goeasyerp/backend/business-logic/tables"
)

// A pasted text is the Try's e-mail: attach_source "email" finds it as a text file
func TestTryTextIsTheEmail(t *testing.T) {
	input, err := tryInput(tables.AIAgentTryInput{Text: "Please send 5 of item 1000", From: "buyer@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	run := &runState{input: input}
	name, data, ok := run.sourceFile("email")
	if !ok || name != "Try.txt" || string(data) != "Please send 5 of item 1000" {
		t.Fatalf("the pasted text is not the e-mail: %q %q %v", name, data, ok)
	}
}

// What a sender writes into the headers is stored as text the database accepts: a NUL or another
// control character in an encoded Subject or From, or invalid UTF-8, never reaches the run row
func TestEmailInputCleansHeaders(t *testing.T) {
	raw := []byte("From: =?utf-8?Q?Buyer=00?= <buyer@example.com>\r\n" +
		"Subject: =?utf-8?Q?Order=00=1B[31m_red=0A?= \xff\r\n" +
		"Message-ID: <a\x01b@example.com>\r\n\r\nLine one\x00\r\nLine\ttwo\x07\r\n")
	input, err := EmailInput(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"from": input.From, "subject": input.Subject, "message id": input.MessageID, "file": input.RawName} {
		for _, r := range value {
			if r < ' ' || r == 0x7f {
				t.Errorf("%s keeps the control character %U: %q", name, r, value)
			}
		}
		if !utf8.ValidString(value) {
			t.Errorf("%s is not valid UTF-8: %q", name, value)
		}
	}
	if strings.ContainsAny(input.Text, "\x00\x07") || !strings.Contains(input.Text, "Line\ttwo") {
		t.Errorf("text %q", input.Text)
	}
	if !strings.Contains(input.Subject, "Order") || !strings.Contains(input.From, "buyer@example.com") {
		t.Errorf("subject %q, from %q", input.Subject, input.From)
	}
}
