package store

import (
	"strings"
	"time"

	"miniredis/internal/resp"
)

const maxDeadlineMillis = int64(253402300799999)

func (s *Store) expireAt(args []string, command string, now time.Time) string {
	name := strings.ToLower(command)
	if len(args) != 3 {
		return resp.Error("wrong number of arguments for '" + name + "' command")
	}
	value, err := parseInteger(args[2])
	if err != nil {
		return resp.Error("value is not an integer or out of range")
	}
	limit := maxDeadlineMillis
	if command == "EXPIREAT" {
		limit /= 1000
	}
	if value > limit {
		return resp.Error("invalid expire time in '" + name + "' command")
	}
	e, ok := s.get(args[1], now)
	if !ok {
		return resp.Integer(0)
	}
	if command == "EXPIREAT" {
		value = max(value, -limit) * 1000
	}
	deadline := time.UnixMilli(value).UTC()
	if !now.Before(deadline) {
		delete(s.data, args[1])
		return resp.Integer(1)
	}
	e.expires = deadline
	s.data[args[1]] = e
	return resp.Integer(1)
}
