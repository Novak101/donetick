package calendar

import (
	"fmt"
	"strings"
	"time"

	chModel "donetick.com/core/internal/chore/model"
)

const icsDateTimeLayout = "20060102T150405Z"

// buildICS renders a circle's chores-with-due-dates as an iCalendar feed. Each chore
// keeps a stable UID across regenerations so a subscriber (Google Calendar, Home
// Assistant) updates the same event in place as a due date moves rather than piling
// up duplicates, and drops a chore from the feed entirely once it's no longer active
// or no longer has a due date - which is also how completing/skipping a chore removes
// it from subscribers' calendars, since GetChores already excludes archived chores.
func buildICS(circleName string, chores []*chModel.Chore, memberNames map[int]string, publicHost string) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	b.WriteString("VERSION:2.0\r\n")
	b.WriteString("PRODID:-//Donetick//Family Chores//EN\r\n")
	b.WriteString("CALSCALE:GREGORIAN\r\n")
	b.WriteString(foldLine(fmt.Sprintf("X-WR-CALNAME:%s Chores", escapeText(circleName))))
	// Hints some clients (not Google) honor to poll more often than their default.
	b.WriteString("REFRESH-INTERVAL;VALUE=DURATION:PT1H\r\n")
	b.WriteString("X-PUBLISHED-TTL:PT1H\r\n")

	now := time.Now().UTC().Format(icsDateTimeLayout)
	for _, chore := range chores {
		if chore.NextDueDate == nil {
			continue
		}

		assignee := "Unassigned"
		if chore.AssignedTo != nil {
			if name, ok := memberNames[*chore.AssignedTo]; ok && name != "" {
				assignee = name
			}
		}

		descLines := []string{fmt.Sprintf("Assigned to: %s", assignee)}
		if chore.Description != nil && *chore.Description != "" {
			descLines = append(descLines, *chore.Description)
		}
		choreURL := ""
		if publicHost != "" {
			choreURL = fmt.Sprintf("%s/chores/%d", strings.TrimRight(publicHost, "/"), chore.ID)
			descLines = append(descLines, fmt.Sprintf("Open in Donetick: %s", choreURL))
		}

		dtstart := chore.NextDueDate.UTC().Format(icsDateTimeLayout)
		dtend := chore.NextDueDate.UTC().Add(30 * time.Minute).Format(icsDateTimeLayout)

		b.WriteString("BEGIN:VEVENT\r\n")
		b.WriteString(foldLine(fmt.Sprintf("UID:donetick-chore-%d@donetick", chore.ID)))
		b.WriteString(fmt.Sprintf("DTSTAMP:%s\r\n", now))
		b.WriteString(fmt.Sprintf("DTSTART:%s\r\n", dtstart))
		b.WriteString(fmt.Sprintf("DTEND:%s\r\n", dtend))
		b.WriteString(foldLine(fmt.Sprintf("SUMMARY:%s — %s", escapeText(chore.Name), escapeText(assignee))))
		b.WriteString(foldLine(fmt.Sprintf("DESCRIPTION:%s", escapeText(strings.Join(descLines, "\n\n")))))
		if choreURL != "" {
			// Unescaped: URL is a URI-value property, not TEXT, so RFC 5545's TEXT
			// escaping (backslashes, commas, semicolons) doesn't apply here - the
			// chore-detail URL this builds never contains any of those characters.
			b.WriteString(foldLine(fmt.Sprintf("URL:%s", choreURL)))
		}
		b.WriteString("END:VEVENT\r\n")
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

// escapeText escapes the characters RFC 5545 reserves in TEXT values.
func escapeText(s string) string {
	r := strings.NewReplacer(
		"\\", "\\\\",
		";", "\\;",
		",", "\\,",
		"\n", "\\n",
	)
	return r.Replace(s)
}

// foldLine wraps a single logical iCalendar content line to RFC 5545's 75-octet
// limit, folding on rune boundaries so a multi-byte character (an emoji icon, an
// accented name) never gets split across the continuation, and appends the
// trailing CRLF. Continuation lines start with a single space per the spec.
func foldLine(line string) string {
	const maxLen = 75
	runes := []rune(line)
	if len(runes) <= maxLen {
		return line + "\r\n"
	}
	var b strings.Builder
	for len(runes) > maxLen {
		b.WriteString(string(runes[:maxLen]))
		b.WriteString("\r\n ")
		runes = runes[maxLen:]
	}
	b.WriteString(string(runes))
	b.WriteString("\r\n")
	return b.String()
}
