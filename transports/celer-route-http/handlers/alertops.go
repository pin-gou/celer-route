package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore/tables"
)

func formatTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

func auditTeamIDForAlertScope(ev *tables.TableAlertEvent) string {
	if ev == nil {
		return ""
	}
	if ev.ScopeType == tables.AlertScopeTeam {
		return strings.TrimSpace(ev.ScopeID)
	}
	return ""
}

// parseAlertEventSilenceUntil parses the shared silence request used by admin
// and team alert-event endpoints. Accepted shapes (exactly one):
//
//	{"duration_seconds": 3600}
//	{"duration": "1h"}  // Go duration or "<n>d"
//	{"until": "2026-12-27T00:00:00Z"}
//
// The resulting deadline must be in the future and no more than
// tables.AlertEventMaxSilenceDuration (7 days) from now.
func parseAlertEventSilenceUntil(body []byte, now time.Time) (time.Time, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	var req struct {
		DurationSeconds *int            `json:"duration_seconds"`
		Duration        json.RawMessage `json:"duration"`
		Until           string          `json:"until"`
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return time.Time{}, errors.New("silence request body is required")
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return time.Time{}, errors.New("invalid silence request payload")
	}
	provided := 0
	if req.DurationSeconds != nil {
		provided++
	}
	if len(bytes.TrimSpace(req.Duration)) > 0 && string(bytes.TrimSpace(req.Duration)) != "null" {
		provided++
	}
	if strings.TrimSpace(req.Until) != "" {
		provided++
	}
	if provided == 0 {
		return time.Time{}, errors.New("provide one of duration_seconds, duration or until")
	}
	if provided > 1 {
		return time.Time{}, errors.New("provide only one of duration_seconds, duration or until")
	}

	maxDuration := tables.AlertEventMaxSilenceDuration
	var until time.Time
	switch {
	case strings.TrimSpace(req.Until) != "":
		raw := strings.TrimSpace(req.Until)
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return time.Time{}, errors.New("until must be an RFC3339 timestamp")
		}
		until = parsed.UTC()
	case req.DurationSeconds != nil:
		secs := *req.DurationSeconds
		if secs <= 0 {
			return time.Time{}, errors.New("duration_seconds must be a positive integer")
		}
		if secs > int(maxDuration/time.Second) {
			return time.Time{}, fmt.Errorf("silence duration cannot exceed %d days", int(maxDuration/(24*time.Hour)))
		}
		until = now.Add(time.Duration(secs) * time.Second)
	default:
		dur, err := parseSilenceDurationRaw(req.Duration)
		if err != nil {
			return time.Time{}, err
		}
		if dur <= 0 {
			return time.Time{}, errors.New("duration must be positive")
		}
		if dur > maxDuration {
			return time.Time{}, fmt.Errorf("silence duration cannot exceed %d days", int(maxDuration/(24*time.Hour)))
		}
		until = now.Add(dur)
	}
	if !until.After(now) {
		return time.Time{}, errors.New("silence deadline must be in the future")
	}
	if until.Sub(now) > maxDuration {
		return time.Time{}, fmt.Errorf("silence deadline cannot be more than %d days from now", int(maxDuration/(24*time.Hour)))
	}
	return until.UTC(), nil
}

func parseSilenceDurationRaw(raw json.RawMessage) (time.Duration, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return 0, errors.New("duration is required")
	}
	var asString string
	if err := json.Unmarshal(trimmed, &asString); err == nil {
		return parseSilenceDurationString(asString)
	}
	var asNumber float64
	if err := json.Unmarshal(trimmed, &asNumber); err == nil {
		if math.IsNaN(asNumber) || math.IsInf(asNumber, 0) || asNumber <= 0 {
			return 0, errors.New("duration must be a positive number of seconds")
		}
		if asNumber > float64(tables.AlertEventMaxSilenceDuration/time.Second) {
			return 0, fmt.Errorf("silence duration cannot exceed %d days", int(tables.AlertEventMaxSilenceDuration/(24*time.Hour)))
		}
		return time.Duration(asNumber) * time.Second, nil
	}
	return 0, errors.New("duration must be a string (e.g. 1h, 7d) or a number of seconds")
}

func parseSilenceDurationString(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("duration is required")
	}
	if strings.HasSuffix(strings.ToLower(s), "d") {
		days, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(s), "d"), 64)
		if err != nil || days <= 0 || math.IsNaN(days) || math.IsInf(days, 0) {
			return 0, errors.New("duration days value is invalid")
		}
		if days > 7 {
			return 0, fmt.Errorf("silence duration cannot exceed %d days", int(tables.AlertEventMaxSilenceDuration/(24*time.Hour)))
		}
		return time.Duration(days * float64(24*time.Hour)), nil
	}
	dur, err := time.ParseDuration(s)
	if err != nil {
		return 0, errors.New("duration must be a valid duration such as 30m, 1h or 7d")
	}
	return dur, nil
}
