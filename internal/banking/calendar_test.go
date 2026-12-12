package banking

import "testing"

func TestBookingWeekIsTheIsoMonday(t *testing.T) {
	cases := []struct{ name, date, monday string }{
		{"a Monday maps to itself", "2026-12-07", "2026-12-07"},
		{"a Sunday maps to the Monday six days earlier", "2026-12-13", "2026-12-07"},
		{"a mid-week day maps to its Monday", "2026-12-09", "2026-12-07"},
		{"a week crossing a month end starts in the previous month", "2026-12-02", "2026-11-30"},
		{"a week crossing a year end starts in the previous year", "2027-01-01", "2026-12-28"},
		{"ISO week 53 of 2020 starts on 2020-12-28", "2021-01-03", "2020-12-28"},
		{"ISO week 1 of 2026 starts on 2025-12-29", "2026-01-01", "2025-12-29"},
		{"a leap day maps to its Monday", "2024-02-29", "2024-02-26"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := BookingWeek(mustDate(c.date))
			if want := mustDate(c.monday); got != want {
				t.Fatalf("BookingWeek(%s) = %s, want %s", c.date, got, want)
			}
		})
	}
}

func TestBookingWeekOfTheFirstRepresentableDaysStopsAtTheEarliestDate(t *testing.T) {
	got := BookingWeek(mustDate("0001-01-03"))
	if want := mustDate("0001-01-01"); got != want {
		t.Fatalf("BookingWeek = %s, want %s", got, want)
	}
}

func TestBookingMonthIsTheFirstOfTheMonth(t *testing.T) {
	cases := []struct{ date, first string }{
		{"2026-12-31", "2026-12-01"},
		{"2026-12-01", "2026-12-01"},
		{"2024-02-29", "2024-02-01"},
		{"2027-01-01", "2027-01-01"},
	}
	for _, c := range cases {
		t.Run(c.date, func(t *testing.T) {
			got := BookingMonth(mustDate(c.date))
			if want := mustDate(c.first); got != want {
				t.Fatalf("BookingMonth(%s) = %s, want %s", c.date, got, want)
			}
		})
	}
}
