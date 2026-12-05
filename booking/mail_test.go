package main

import (
	"io"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestConfirmationMail(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Warsaw")
	start := time.Date(2026, 12, 7, 10, 0, 0, 0, loc)
	cfg := Config{FromEmail: "tomasz@example.pl", FromName: "Tomasz Werbicki", PhoneShown: "796 244 296", PhoneTel: "+48796244296"}
	raw, err := buildConfirmation(cfg, mail.Address{Name: "Zażółć <b>", Address: "a@b.pl"}, start, "https://meet.google.com/abc")
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	subj, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if subj != "Nieokiełznani / Potwierdzenie rozmowy" {
		t.Fatalf("subject = %q", subj)
	}
	if _, err := m.Header.AddressList("To"); err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(m.Body)
	if len(body) == 0 {
		t.Fatal("empty body")
	}
}
