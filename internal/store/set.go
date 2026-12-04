package store

import (
	"strings"
	"time"

	"miniredis/internal/resp"
)

// Called under the store lock. Validate all options before touching the key.
func (s *Store) set(args []string, now time.Time) string {
	if len(args) < 3 {
		return resp.Error("wrong number of arguments for 'set' command")
	}
	condition := ""
	hasExpiry, keepTTL := false, false
	var duration time.Duration
	for i := 3; i < len(args); i++ {
		option := strings.ToUpper(args[i])
		switch option {
		case "NX", "XX":
			if condition != "" {
				return resp.Error("syntax error")
			}
			condition = option
		case "KEEPTTL":
			if keepTTL || hasExpiry {
				return resp.Error("syntax error")
			}
			keepTTL = true
		case "EX", "PX":
			if hasExpiry || keepTTL || i+1 >= len(args) {
				return resp.Error("syntax error")
			}
			i++
			unit := time.Second
			if option == "PX" {
				unit = time.Millisecond
			}
			var ok bool
			duration, ok = expiry(args[i], unit)
			if !ok {
				return resp.Error("invalid expire time in 'set' command")
			}
			hasExpiry = true
		default:
			return resp.Error("syntax error")
		}
	}
	previous, exists := s.get(args[1], now)
	if (condition == "NX" && exists) || (condition == "XX" && !exists) {
		return resp.NullBulk
	}
	e := entry{value: args[2]}
	if keepTTL {
		e.expires = previous.expires
	}
	if hasExpiry {
		e.expires = now.Add(duration)
	}
	s.data[args[1]] = e
	return resp.Simple("OK")
}
