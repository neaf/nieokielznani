package main

import "time"

// Rules describes when bookings are allowed. All hours are in Loc.
type Rules struct {
	Loc         *time.Location
	Slot        time.Duration
	Step        time.Duration // gap between offered start times inside a window
	Buffer      time.Duration
	Windows     map[time.Weekday][]Window
	MinNotice   time.Duration
	HorizonDays int
}

// Window is a bookable range of a day, in minutes after midnight.
type Window struct{ From, To int }

type Interval struct{ Start, End time.Time }

type Day struct {
	Date  string   `json:"date"`
	Slots []string `json:"slots"`
}

// Candidates lists every slot start the rules allow, before busy times are applied.
func (r Rules) Candidates(now time.Time) []time.Time {
	local := now.In(r.Loc)
	earliest := now.Add(r.MinNotice)
	var out []time.Time
	for i := 0; i <= r.HorizonDays; i++ {
		d := time.Date(local.Year(), local.Month(), local.Day()+i, 0, 0, 0, 0, r.Loc)
		for _, w := range r.Windows[d.Weekday()] {
			open := time.Date(d.Year(), d.Month(), d.Day(), 0, w.From, 0, 0, r.Loc)
			close := time.Date(d.Year(), d.Month(), d.Day(), 0, w.To, 0, 0, r.Loc)
			for t := open; !t.Add(r.Slot).After(close); t = t.Add(r.Step) {
				if t.Before(earliest) {
					continue
				}
				out = append(out, t)
			}
		}
	}
	return out
}

// Free drops candidates whose slot, widened by the buffer on both sides, overlaps a busy interval.
func (r Rules) Free(cands []time.Time, busy []Interval) []time.Time {
	var out []time.Time
	for _, c := range cands {
		if r.IsFree(c, busy) {
			out = append(out, c)
		}
	}
	return out
}

func (r Rules) IsFree(start time.Time, busy []Interval) bool {
	from := start.Add(-r.Buffer)
	to := start.Add(r.Slot + r.Buffer)
	for _, b := range busy {
		if b.Start.Before(to) && b.End.After(from) {
			return false
		}
	}
	return true
}

func (r Rules) GroupByDay(slots []time.Time) []Day {
	var days []Day
	for _, s := range slots {
		s = s.In(r.Loc)
		date := s.Format("2006-01-02")
		if len(days) == 0 || days[len(days)-1].Date != date {
			days = append(days, Day{Date: date})
		}
		d := &days[len(days)-1]
		d.Slots = append(d.Slots, s.Format(time.RFC3339))
	}
	return days
}

// Window is the time range a freebusy query must cover for the whole horizon.
func (r Rules) Window(now time.Time) (time.Time, time.Time) {
	return now.Add(-r.Buffer), now.AddDate(0, 0, r.HorizonDays+2)
}
