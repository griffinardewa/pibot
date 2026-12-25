package business

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DayHours defines one day's operating window in HH:MM (24-hour local time).
type DayHours struct {
	Open   string `json:"open"`   // e.g. "08:00"
	Close  string `json:"close"`  // e.g. "21:00"
	Closed bool   `json:"closed"` // true when closed all day
}

// OperatingHours maps lowercase English weekday keys ("mon".."sun") to DayHours.
type OperatingHours map[string]DayHours

// NormalizeMatchType constrains FAQ match types to valid values.
func NormalizeMatchType(mt string) string {
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "exact":
		return "exact"
	case "starts_with", "startswith", "prefix":
		return "starts_with"
	default:
		return "contains"
	}
}

// MatchFAQ returns the highest-priority enabled FAQ rule matching text.
func MatchFAQ(text string, rules []FAQRule) (FAQRule, bool) {
	clean := normalizeText(text)
	if clean == "" || len(rules) == 0 {
		return FAQRule{}, false
	}
	sorted := make([]FAQRule, len(rules))
	copy(sorted, rules)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority > sorted[j].Priority
		}
		return sorted[i].ID < sorted[j].ID
	})

	for _, rule := range sorted {
		if !rule.Enabled || strings.TrimSpace(rule.ReplyText) == "" {
			continue
		}
		mt := NormalizeMatchType(rule.MatchType)
		for _, kw := range rule.Keywords {
			k := normalizeText(kw)
			if k == "" {
				continue
			}
			switch mt {
			case "exact":
				if clean == k {
					return rule, true
				}
			case "starts_with":
				if strings.HasPrefix(clean, k) {
					return rule, true
				}
			default:
				if strings.Contains(clean, k) {
					return rule, true
				}
			}
		}
	}
	return FAQRule{}, false
}

// IsHandoffTrigger reports whether the customer is asking to speak with a human admin/CS.
func IsHandoffTrigger(text string) bool {
	clean := normalizeText(text)
	switch clean {
	case "admin", "cs", "operator", "bantuan", "hubungi admin", "bicara admin", "chat admin", "minta admin":
		return true
	}
	return strings.HasPrefix(clean, "hubungi admin") || strings.HasPrefix(clean, "chat admin")
}

// IsWithinOperatingHours returns true when now falls inside the configured schedule.
// An empty schedule means always open (24/7).
func IsWithinOperatingHours(hours OperatingHours, timezone string, now time.Time) bool {
	if len(hours) == 0 {
		return true
	}
	loc := loadTimezone(timezone)
	local := now.In(loc)
	key := weekdayKey(local.Weekday())
	day, ok := hours[key]
	if !ok {
		return true
	}
	if day.Closed {
		return false
	}
	openMin, okOpen := parseHHMM(day.Open)
	closeMin, okClose := parseHHMM(day.Close)
	if !okOpen || !okClose {
		return true
	}
	curMin := local.Hour()*60 + local.Minute()
	if closeMin > openMin {
		return curMin >= openMin && curMin < closeMin
	}
	if closeMin < openMin {
		// Overnight window, e.g. 20:00 - 04:00
		return curMin >= openMin || curMin < closeMin
	}
	return true
}

func loadTimezone(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = "Asia/Jakarta"
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	switch tz {
	case "Asia/Makassar":
		return time.FixedZone("WITA", 8*3600)
	case "Asia/Jayapura":
		return time.FixedZone("WIT", 9*3600)
	default:
		return time.FixedZone("WIB", 7*3600)
	}
}

func weekdayKey(w time.Weekday) string {
	switch w {
	case time.Monday:
		return "mon"
	case time.Tuesday:
		return "tue"
	case time.Wednesday:
		return "wed"
	case time.Thursday:
		return "thu"
	case time.Friday:
		return "fri"
	case time.Saturday:
		return "sat"
	default:
		return "sun"
	}
}

func parseHHMM(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, errH := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func normalizeText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// ParseKeywords splits comma-separated keywords into a clean slice.
func ParseKeywords(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		k := strings.TrimSpace(p)
		lk := strings.ToLower(k)
		if k == "" {
			continue
		}
		if _, dup := seen[lk]; dup {
			continue
		}
		seen[lk] = struct{}{}
		out = append(out, k)
	}
	return out
}

// FormatAwayMessage returns a clean fallback when away_message is blank.
func FormatAwayMessage(custom, businessName string) string {
	if msg := strings.TrimSpace(custom); msg != "" {
		return msg
	}
	if name := strings.TrimSpace(businessName); name != "" {
		return fmt.Sprintf("Terima kasih sudah menghubungi %s. Saat ini kami sedang di luar jam operasional. Pesan Anda akan dibalas segera saat kami buka kembali.", name)
	}
	return "Terima kasih sudah menghubungi kami. Saat ini kami sedang di luar jam operasional. Pesan Anda akan dibalas segera saat kami buka kembali."
}
