# Booking backend

One Go binary. Serves the booking page, computes free slots from Google Calendar, creates the event with a Meet link and sends a Polish confirmation from your Workspace address. No database.

## Google setup (once)

1. Google Cloud Console: new project, enable **Google Calendar API** and **Gmail API**.
2. OAuth consent screen: user type **Internal** (Workspace). An External app in Testing mode expires refresh tokens after 7 days.
3. Credentials: create an OAuth client of type **Desktop app**. Copy the client ID and secret into `.env`.
4. Set `FROM_EMAIL` in `.env` to the signed-in address (or one of its send-as aliases) and `CALENDAR_NAME` to the calendar to book into.
5. Run `go run . auth`, open the printed URL, sign in, paste the printed `GOOGLE_REFRESH_TOKEN` into `.env`.

## Local run

```
cp .env.example .env   # fill in
go run .               # http://127.0.0.1:8080
go test ./...
```

## Deploy to EC2 (Amazon Linux 2023, t3.nano or t4g.nano)

Launch the instance with `deploy/cloud-init.sh` pasted into User data. It installs Caddy, creates the `booking` user and the systemd units. Security group: open 22, 80 and 443. Port 8080 listens on 127.0.0.1 only.

Every deploy, from `booking/`:

```
deploy/deploy.sh <elastic-ip> <key.pem>
```

It builds the Linux binary, copies it and `.env`, and restarts the service. Logs: `journalctl -u booking`.

## Cutover from TidyCal

1. Point the DNS record for `booking.nieokielznani.pl` (now a CNAME to TidyCal) to the EC2 public IP with an A record.
2. Caddy fetches the TLS certificate on the first request, which takes a few seconds.
3. The link in `index.html` (`https://booking.nieokielznani.pl/poznajmy-sie`) already matches the new route.

## Behavior

- Slots: 60 minutes, start times every 30 minutes (`STEP_MINUTES`), Europe/Warsaw. Mon to Thu 7:00 to 9:00 and 16:30 to 18:00, Fri 7:00 to 9:00 (`SCHEDULE`, 1 is Monday, 7 is Sunday). 15 minute buffer, 12 hours notice, 30 day horizon. All set in `.env`.
- Busy times come from Calendar freebusy, cached 30 seconds. The booking request rechecks fresh and a mutex serializes inserts.
- Google emails the calendar invite from the signed-in account. The service sends the confirmation text separately from `FROM_EMAIL`, which must be that account or a verified send-as alias.
- `CALENDAR_NAME` picks the calendar by name. Only that calendar is checked for busy times.
- Limits: 3 bookings per hour per IP, honeypot field, 8 KB request body.
- If the confirmation mail fails, the event still exists and the error is logged (`journalctl -u booking`).
