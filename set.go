package main

import (
	"strings"
	"time"
)

// Called under the store lock. Validate all options before touching the key.
func (s *Store) set(args []string, now time.Time) string {
	if len(args) < 3 {
		return failure("wrong number of arguments for 'set' command")
	}
	condition := ""
	hasExpiry, keepTTL := false, false
	var duration time.Duration
	for i := 3; i < len(args); i++ {
		option := strings.ToUpper(args[i])
		switch option {
		case "NX", "XX":
			if condition != "" {
				return failure("syntax error")
			}
			condition = option
		case "KEEPTTL":
			if keepTTL || hasExpiry {
				return failure("syntax error")
			}
			keepTTL = true
		case "EX", "PX":
			if hasExpiry || keepTTL || i+1 >= len(args) {
				return failure("syntax error")
			}
			i++
			unit := time.Second
			if option == "PX" {
				unit = time.Millisecond
			}
			var ok bool
			duration, ok = expiry(args[i], unit)
			if !ok {
				return failure("invalid expire time in 'set' command")
			}
			hasExpiry = true
		default:
			return failure("syntax error")
		}
	}
	previous, exists := s.get(args[1], now)
	if (condition == "NX" && exists) || (condition == "XX" && !exists) {
		return nullBulk
	}
	e := entry{value: args[2]}
	if keepTTL {
		e.expires = previous.expires
	}
	if hasExpiry {
		e.expires = now.Add(duration)
	}
	s.data[args[1]] = e
	return simple("OK")
}
