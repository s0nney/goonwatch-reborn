package tracker

import (
	"fmt"
	"time"
)

// Day is a UTC calendar date expressed as days since 1970-01-01. Integer days make
// streak arithmetic trivial and immune to DST/clock-time issues.
type Day int

const dayLayout = "2006-01-02"

// DayOf returns the UTC calendar day containing t.
func DayOf(t time.Time) Day {
	u := t.UTC()
	return Day(time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// ParseDay parses a YYYY-MM-DD date.
func ParseDay(s string) (Day, error) {
	t, err := time.Parse(dayLayout, s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a date in YYYY-MM-DD format", s)
	}
	return DayOf(t), nil
}

func (d Day) Time() time.Time { return time.Unix(int64(d)*86400, 0).UTC() }

func (d Day) String() string { return d.Time().Format(dayLayout) }

// Clock supplies the current time; tests substitute a fixed one.
type Clock func() time.Time

func (c Clock) Today() Day { return DayOf(c()) }
