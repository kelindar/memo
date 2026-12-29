package main

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/kelindar/memo"
)

var relativeDate = regexp.MustCompile(`(?i)\b(yesterday|tomorrow|(?:previous|last|next|following) (?:day|week|month|year))\b`)

func resolveDates(text string, at time.Time) string {
	return relativeDate.ReplaceAllStringFunc(text, func(match string) string {
		phrase := strings.ToLower(match)
		step := 1
		if phrase == "yesterday" || strings.HasPrefix(phrase, "previous") || strings.HasPrefix(phrase, "last") {
			step = -1
		}
		var date string
		switch {
		case strings.HasSuffix(phrase, "year"):
			date = at.AddDate(step, 0, 0).Format("2006")
		case strings.HasSuffix(phrase, "month"):
			date = at.AddDate(0, step, 1-at.Day()).Format("2006-01")
		case strings.HasSuffix(phrase, "week"):
			monday := at.AddDate(0, 0, 7*step-(int(at.Weekday())+6)%7)
			date = monday.Format(time.DateOnly) + " to " + monday.AddDate(0, 0, 6).Format(time.DateOnly)
		default:
			date = at.AddDate(0, 0, step).Format(time.DateOnly)
		}
		return match + " (" + date + ")"
	})
}

func packing(episodes []memo.Episode, dates map[string]string) ([]string, error) {
	var texts []string
	for _, chronological := range []bool{false, true} {
		for _, resolve := range []bool{false, true} {
			selected := make([]memo.Episode, 0, len(episodes))
			remaining := budget
			for _, e := range episodes {
				if resolve && e.Start.Format(time.DateOnly) == e.End.Format(time.DateOnly) {
					e.Narrative = resolveDates(e.Narrative, e.Start)
				}
				if chronological {
					size := len(dated(e, dates))
					if size > remaining {
						continue
					}
					remaining -= size
				}
				selected = append(selected, e)
			}
			if chronological {
				slices.SortStableFunc(selected, func(a, b memo.Episode) int { return a.Start.Compare(b.Start) })
			}
			text, err := pack(evidence(selected, nil, false), dates)
			if err != nil {
				return nil, err
			}
			texts = append(texts, text)
		}
	}
	return texts, nil
}
