package report

import (
	"fmt"
	"time"
)

// PeriodFor вычисляет период отчёта относительно момента now (в часовом поясе now).
//
//	prev_week    — понедельник–воскресенье прошлой недели;
//	prev_month   — прошлый календарный месяц;
//	last_N_days  — N полных дней до вчерашнего включительно.
func PeriodFor(periodType string, now time.Time) (time.Time, time.Time, error) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	switch periodType {
	case "prev_week":
		wd := int(today.Weekday())
		if wd == 0 {
			wd = 7
		}
		monThis := today.AddDate(0, 0, -(wd - 1))
		return monThis.AddDate(0, 0, -7), monThis.AddDate(0, 0, -1), nil
	case "prev_month":
		first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
		return first.AddDate(0, -1, 0), first.AddDate(0, 0, -1), nil
	case "last_7_days":
		return yesterday.AddDate(0, 0, -6), yesterday, nil
	case "last_14_days":
		return yesterday.AddDate(0, 0, -13), yesterday, nil
	case "last_30_days":
		return yesterday.AddDate(0, 0, -29), yesterday, nil
	}
	return time.Time{}, time.Time{}, fmt.Errorf("unknown period type %q", periodType)
}
