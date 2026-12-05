package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/calendar/v3"
	"google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

var scopes = []string{
	calendar.CalendarEventsScope,
	calendar.CalendarFreebusyScope,
	calendar.CalendarCalendarlistReadonlyScope,
	gmail.GmailSendScope,
}

func oauthConfig(c Config) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		Endpoint:     google.Endpoint,
		Scopes:       scopes,
	}
}

type Google struct {
	cal   *calendar.Service
	mail  *gmail.Service
	calID string
}

func NewGoogle(ctx context.Context, c Config) (*Google, error) {
	ts := oauthConfig(c).TokenSource(ctx, &oauth2.Token{RefreshToken: c.RefreshToken})
	cal, err := calendar.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, err
	}
	mail, err := gmail.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, err
	}
	g := &Google{cal: cal, mail: mail, calID: c.CalendarID}
	if c.CalendarName != "" {
		if g.calID, err = g.findCalendar(ctx, c.CalendarName); err != nil {
			return nil, err
		}
	}
	return g, nil
}

// findCalendar returns the ID of the calendar with this exact name, so .env needs no opaque ID.
func (g *Google) findCalendar(ctx context.Context, name string) (string, error) {
	list, err := g.cal.CalendarList.List().Context(ctx).Do()
	if err != nil {
		return "", err
	}
	for _, e := range list.Items {
		if e.Summary == name || e.SummaryOverride == name {
			return e.Id, nil
		}
	}
	return "", fmt.Errorf("calendar %q not found in this account", name)
}

func (g *Google) Busy(ctx context.Context, from, to time.Time) ([]Interval, error) {
	resp, err := g.cal.Freebusy.Query(&calendar.FreeBusyRequest{
		TimeMin: from.Format(time.RFC3339),
		TimeMax: to.Format(time.RFC3339),
		Items:   []*calendar.FreeBusyRequestItem{{Id: g.calID}},
	}).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	var out []Interval
	for id, cal := range resp.Calendars {
		if len(cal.Errors) > 0 {
			return nil, fmt.Errorf("freebusy %s: %s", id, cal.Errors[0].Reason)
		}
		for _, b := range cal.Busy {
			s, err1 := time.Parse(time.RFC3339, b.Start)
			e, err2 := time.Parse(time.RFC3339, b.End)
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("freebusy: bad period %q-%q", b.Start, b.End)
			}
			out = append(out, Interval{s, e})
		}
	}
	return out, nil
}

type Booking struct {
	Start time.Time
	End   time.Time
	Name  string
	Email string
	Phone string
	Note  string
}

// CreateEvent inserts the event with a Meet link and lets Google email the invite to the client.
func (g *Google) CreateEvent(ctx context.Context, b Booking, tz string) (*calendar.Event, error) {
	desc := fmt.Sprintf("Imię: %s\nEmail: %s\nTelefon: %s\n\n%s", b.Name, b.Email, b.Phone, b.Note)
	ev := &calendar.Event{
		Summary:     "Nieokiełznani / " + b.Name,
		Description: desc,
		Start:       &calendar.EventDateTime{DateTime: b.Start.Format(time.RFC3339), TimeZone: tz},
		End:         &calendar.EventDateTime{DateTime: b.End.Format(time.RFC3339), TimeZone: tz},
		Attendees:   []*calendar.EventAttendee{{Email: b.Email, DisplayName: b.Name}},
		ConferenceData: &calendar.ConferenceData{
			CreateRequest: &calendar.CreateConferenceRequest{
				RequestId:             randomID(),
				ConferenceSolutionKey: &calendar.ConferenceSolutionKey{Type: "hangoutsMeet"},
			},
		},
	}
	return g.cal.Events.Insert(g.calID, ev).
		ConferenceDataVersion(1).SendUpdates("all").Context(ctx).Do()
}

func (g *Google) SendMail(ctx context.Context, raw []byte) error {
	msg := &gmail.Message{Raw: base64.URLEncoding.EncodeToString(raw)}
	_, err := g.mail.Users.Messages.Send("me", msg).Context(ctx).Do()
	return err
}

func randomID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
