package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"mime"
	"net/mail"
	"strings"
	"time"
)

var plWeekdays = [...]string{"niedziela", "poniedziałek", "wtorek", "środa", "czwartek", "piątek", "sobota"}
var plMonths = [...]string{"stycznia", "lutego", "marca", "kwietnia", "maja", "czerwca", "lipca", "sierpnia", "września", "października", "listopada", "grudnia"}

// formatPL renders "poniedziałek, 7 grudnia 2026, 10:00".
func formatPL(t time.Time) string {
	return fmt.Sprintf("%s, %d %s %d, %s", plWeekdays[t.Weekday()], t.Day(), plMonths[t.Month()-1], t.Year(), t.Format("15:04"))
}

var confirmation = template.Must(template.New("confirmation").Parse(`<p>Cześć,</p>

<p>Dzięki wielkie za umówienie rozmowy. Jest ona kompletnie darmowa i ma na celu wstępne zaznajomienie się z waszą sytuacją i przekonanie się czy chcemy razem dalej popracować.</p>

<p>Nie wymaga ona żadnego przygotowania poza zebraniem odrobiny dobrego nastawienia.</p>

<p>W osobnym mailu powinno przyjść zaproszenie do wydarzenia w kalendarzu. Możemy zrobić wideokonferencję bądź porozmawiać przez telefon. Będę czekał tu i tu.</p>

<p>W razie czego potwierdzam tutaj wszystkie detale:<br>
Czas spotkania: <b>{{.Start}}</b><br>
{{if .Meet}}Link do wideokonferencji: <b><a href="{{.Meet}}">{{.Meet}}</a></b><br>
{{end}}Numer telefonu: <b><a href="tel:{{.PhoneTel}}">{{.PhoneShown}}</a></b>
</p>
<p>Jeśli trzeba coś poprzesuwać, czekam na znak.</p>

<p>Do zobaczenia!</p>
`))

type confirmationData struct {
	Start      string
	Meet       string
	PhoneShown string
	PhoneTel   string
}

func buildConfirmation(c Config, to mail.Address, start time.Time, meet string) ([]byte, error) {
	var body bytes.Buffer
	err := confirmation.Execute(&body, confirmationData{
		Start: formatPL(start), Meet: meet, PhoneShown: c.PhoneShown, PhoneTel: c.PhoneTel,
	})
	if err != nil {
		return nil, err
	}
	from := mail.Address{Name: c.FromName, Address: c.FromEmail}
	var msg bytes.Buffer
	h := func(k, v string) { fmt.Fprintf(&msg, "%s: %s\r\n", k, v) }
	h("From", from.String())
	h("To", to.String())
	h("Reply-To", from.String())
	h("Subject", mime.QEncoding.Encode("utf-8", "Nieokiełznani / Potwierdzenie rozmowy"))
	h("MIME-Version", "1.0")
	h("Content-Type", `text/html; charset="UTF-8"`)
	h("Content-Transfer-Encoding", "base64")
	msg.WriteString("\r\n")
	msg.WriteString(wrap64(body.Bytes()))
	return msg.Bytes(), nil
}

func wrap64(b []byte) string {
	enc := base64.StdEncoding.EncodeToString(b)
	var out strings.Builder
	for len(enc) > 76 {
		out.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	out.WriteString(enc + "\r\n")
	return out.String()
}

// cleanHeaderValue rejects CR and LF so user input cannot inject mail headers.
func cleanHeaderValue(s string) bool {
	return !strings.ContainsAny(s, "\r\n")
}
