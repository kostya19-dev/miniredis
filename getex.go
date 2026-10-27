package main

import (
	"strings"
	"time"
)

// Вызывается под блокировкой Store: чтение и смена срока жизни неделимы.
func (s *Store) getex(args []string, now time.Time) string {
	if len(args) < 2 {
		return failure("wrong number of arguments for 'getex' command")
	}
	var deadline time.Time
	if len(args) > 2 {
		option := strings.ToUpper(args[2])
		switch option {
		case "PERSIST":
			if len(args) != 3 {
				return failure("syntax error")
			}
		case "EX", "PX", "EXAT", "PXAT":
			if len(args) != 4 {
				return failure("syntax error")
			}
			if option == "EX" || option == "PX" {
				unit := time.Second
				if option == "PX" {
					unit = time.Millisecond
				}
				duration, ok := expiry(args[3], unit)
				if !ok {
					return failure("invalid expire time in 'getex' command")
				}
				deadline = now.Add(duration)
			} else {
				value, err := parseInteger(args[3])
				// Снимки хранят даты в RFC 3339: допустимы годы до 9999.
				maximum := int64(253402300799999)
				if option == "EXAT" {
					maximum /= 1000
				}
				if err != nil || value <= 0 || value > maximum {
					return failure("invalid expire time in 'getex' command")
				}
				if option == "EXAT" {
					value *= 1000
				}
				deadline = time.UnixMilli(value).UTC()
			}
		default:
			return failure("syntax error")
		}
	}
	previous, exists := s.get(args[1], now)
	if !exists {
		return nullBulk
	}
	if len(args) > 2 {
		if !deadline.IsZero() && !now.Before(deadline) {
			delete(s.data, args[1])
		} else {
			previous.expires = deadline
			s.data[args[1]] = previous
		}
	}
	return bulk(previous.value)
}
