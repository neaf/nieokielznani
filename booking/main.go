package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

//go:embed web
var webFS embed.FS

type Config struct {
	Addr         string
	ClientID     string
	ClientSecret string
	RefreshToken string
	CalendarID   string
	FromEmail    string
	FromName     string
	CalendarName string
	PhoneShown   string
	PhoneTel     string
	TZ           string
	Rules        Rules
}

func loadConfig() (Config, error) {
	loadDotEnv(".env")
	tz := env("TZ_NAME", "Europe/Warsaw")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return Config{}, err
	}
	windows, err := parseSchedule(env("SCHEDULE", defaultSchedule))
	if err != nil {
		return Config{}, err
	}
	c := Config{
		Addr:         env("ADDR", "127.0.0.1:8080"),
		ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
		RefreshToken: os.Getenv("GOOGLE_REFRESH_TOKEN"),
		CalendarID:   env("CALENDAR_ID", "primary"),
		FromEmail:    os.Getenv("FROM_EMAIL"),
		CalendarName: os.Getenv("CALENDAR_NAME"),
		FromName:     env("FROM_NAME", "Tomasz Werbicki"),
		PhoneShown:   env("PHONE_SHOWN", "796 244 296"),
		PhoneTel:     env("PHONE_TEL", "+48796244296"),
		TZ:           tz,
		Rules: Rules{
			Loc:         loc,
			Slot:        time.Duration(envInt("SLOT_MINUTES", 60)) * time.Minute,
			Step:        time.Duration(envInt("STEP_MINUTES", 30)) * time.Minute,
			Buffer:      time.Duration(envInt("BUFFER_MINUTES", 15)) * time.Minute,
			Windows:     windows,
			MinNotice:   time.Duration(envInt("MIN_NOTICE_HOURS", 12)) * time.Hour,
			HorizonDays: envInt("HORIZON_DAYS", 30),
		},
	}
	if c.ClientID == "" || c.ClientSecret == "" {
		return c, errors.New("GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET are required")
	}
	return c, nil
}

// defaultSchedule: Monday to Thursday 7:00-9:00 and 16:30-18:00, Friday 7:00-9:00.
const defaultSchedule = "1-4=07:00-09:00,16:30-18:00;5=07:00-09:00"

// parseSchedule reads "1-4=07:00-09:00,16:30-18:00;5=07:00-09:00" (1 is Monday, 7 is Sunday).
func parseSchedule(spec string) (map[time.Weekday][]Window, error) {
	out := map[time.Weekday][]Window{}
	for _, rule := range strings.Split(spec, ";") {
		days, wins, ok := strings.Cut(strings.TrimSpace(rule), "=")
		if !ok {
			return nil, fmt.Errorf("SCHEDULE: bad rule %q", rule)
		}
		lo, hi, isRange := strings.Cut(days, "-")
		if !isRange {
			hi = lo
		}
		first, err1 := strconv.Atoi(lo)
		last, err2 := strconv.Atoi(hi)
		if err1 != nil || err2 != nil || first < 1 || last > 7 || first > last {
			return nil, fmt.Errorf("SCHEDULE: bad days %q", days)
		}
		var ws []Window
		for _, w := range strings.Split(wins, ",") {
			from, to, ok := strings.Cut(w, "-")
			f, e1 := parseClock(from)
			t, e2 := parseClock(to)
			if !ok || e1 != nil || e2 != nil || f >= t {
				return nil, fmt.Errorf("SCHEDULE: bad window %q", w)
			}
			ws = append(ws, Window{f, t})
		}
		for d := first; d <= last; d++ {
			out[time.Weekday(d%7)] = ws
		}
	}
	return out, nil
}

func parseClock(s string) (int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	return t.Hour()*60 + t.Minute(), err
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}

// loadDotEnv sets variables from a KEY=VALUE file without overriding the real environment.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		k, v, ok := strings.Cut(line, "=")
		if line == "" || line[0] == '#' || !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if os.Getenv(k) == "" {
			os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
}

type Server struct {
	cfg Config
	g   *Google

	bookMu sync.Mutex // serializes the check-then-insert so two clients cannot take one slot

	cacheMu   sync.Mutex
	cacheAt   time.Time
	cacheBusy []Interval

	limiter *limiter
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	if len(os.Args) > 1 && os.Args[1] == "auth" {
		runAuth(cfg)
		return
	}
	if cfg.RefreshToken == "" || cfg.FromEmail == "" {
		slog.Error("config", "err", "GOOGLE_REFRESH_TOKEN and FROM_EMAIL are required (run: booking auth)")
		os.Exit(1)
	}
	g, err := NewGoogle(context.Background(), cfg)
	if err != nil {
		slog.Error("google", "err", err)
		os.Exit(1)
	}
	s := &Server{cfg: cfg, g: g, limiter: newLimiter(3, time.Hour)}

	web, _ := fs.Sub(webFS, "web")
	static := http.FileServerFS(web)
	index := func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/"
		static.ServeHTTP(w, r)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", index)
	mux.HandleFunc("GET /poznajmy-sie", index)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/slots", s.handleSlots)
	mux.HandleFunc("POST /api/book", s.handleBook)
	mux.Handle("GET /", static)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           secureHeaders(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	slog.Info("listening", "addr", cfg.Addr)
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("server", "err", err)
		os.Exit(1)
	}
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) busy(ctx context.Context, now time.Time) ([]Interval, error) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if s.cacheBusy != nil && now.Sub(s.cacheAt) < 30*time.Second {
		return s.cacheBusy, nil
	}
	from, to := s.cfg.Rules.Window(now)
	b, err := s.g.Busy(ctx, from, to)
	if err != nil {
		return nil, err
	}
	if b == nil {
		b = []Interval{}
	}
	s.cacheBusy, s.cacheAt = b, now
	return b, nil
}

func (s *Server) invalidate() {
	s.cacheMu.Lock()
	s.cacheBusy = nil
	s.cacheMu.Unlock()
}

func (s *Server) handleSlots(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	busy, err := s.busy(r.Context(), now)
	if err != nil {
		slog.Error("freebusy", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "calendar_unavailable"})
		return
	}
	rules := s.cfg.Rules
	days := rules.GroupByDay(rules.Free(rules.Candidates(now), busy))
	if days == nil {
		days = []Day{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tz": s.cfg.TZ, "days": days})
}

type bookRequest struct {
	Start   string `json:"start"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
	Note    string `json:"note"`
	Company string `json:"company"` // honeypot, humans leave it empty
}

func (s *Server) handleBook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req bookRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
		return
	}
	if req.Company != "" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"}) // pretend success to bots
		return
	}
	if !s.limiter.allow(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited"})
		return
	}
	req.Name, req.Phone, req.Note = strings.TrimSpace(req.Name), strings.TrimSpace(req.Phone), strings.TrimSpace(req.Note)
	addr, err := mail.ParseAddress(strings.TrimSpace(req.Email))
	start, terr := time.Parse(time.RFC3339, req.Start)
	switch {
	case err != nil || !cleanHeaderValue(req.Email) || !strings.Contains(addr.Address, "."):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_email"})
		return
	case req.Name == "" || len(req.Name) > 100 || !cleanHeaderValue(req.Name):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_name"})
		return
	case len(req.Phone) > 30 || len(req.Note) > 1000 || terr != nil:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
		return
	}
	// Reply and invite go to the bare address, so a display name in the field cannot spoof the recipient.
	toAddr := mail.Address{Name: req.Name, Address: addr.Address}

	rules := s.cfg.Rules
	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	now := time.Now()
	allowed := false
	for _, c := range rules.Candidates(now) {
		if c.Equal(start) {
			allowed = true
			break
		}
	}
	if !allowed {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "slot_unavailable"})
		return
	}
	busy, err := s.g.Busy(r.Context(), start.Add(-rules.Buffer), start.Add(rules.Slot+rules.Buffer))
	if err != nil {
		slog.Error("freebusy", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "calendar_unavailable"})
		return
	}
	if !rules.IsFree(start, busy) {
		s.invalidate()
		writeJSON(w, http.StatusConflict, map[string]string{"error": "slot_unavailable"})
		return
	}
	start = start.In(rules.Loc)
	ev, err := s.g.CreateEvent(r.Context(), Booking{
		Start: start, End: start.Add(rules.Slot), Name: req.Name,
		Email: addr.Address, Phone: req.Phone, Note: req.Note,
	}, s.cfg.TZ)
	if err != nil {
		slog.Error("create event", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "calendar_unavailable"})
		return
	}
	s.invalidate()
	slog.Info("booked", "start", start.Format(time.RFC3339), "event", ev.Id)

	// The event exists at this point, so a mail failure is logged and the booking still counts.
	raw, err := buildConfirmation(s.cfg, toAddr, start, ev.HangoutLink)
	if err == nil {
		err = s.g.SendMail(r.Context(), raw)
	}
	if err != nil {
		slog.Error("confirmation mail", "err", err, "event", ev.Id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "start": start.Format(time.RFC3339), "meet": ev.HangoutLink})
}

// runAuth performs the one-time OAuth consent and prints the refresh token.
func runAuth(cfg Config) {
	oc := oauthConfig(cfg)
	oc.RedirectURL = "http://localhost:8085/callback"
	b := make([]byte, 8)
	rand.Read(b)
	state := hex.EncodeToString(b)
	url := oc.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"))
	fmt.Println("Open this URL and sign in with the Workspace account that owns the calendar:")
	fmt.Println(url)

	done := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "bad state", http.StatusBadRequest)
			return
		}
		tok, err := oc.Exchange(r.Context(), r.URL.Query().Get("code"))
		if err != nil || tok.RefreshToken == "" {
			http.Error(w, "no refresh token, revoke app access in your Google account and retry", http.StatusBadRequest)
			done <- ""
			return
		}
		fmt.Fprint(w, "Done. Return to the terminal.")
		done <- tok.RefreshToken
	})
	srv := &http.Server{Addr: "127.0.0.1:8085", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.ListenAndServe()
	rt := <-done
	srv.Shutdown(context.Background())
	if rt == "" {
		os.Exit(1)
	}
	fmt.Println("\nGOOGLE_REFRESH_TOKEN=" + rt)
}
