package store

import (
	"math"
	"strconv"
	"strings"
	"time"

	"miniredis/internal/resp"
)

func (s *Store) increment(args []string, command string, now time.Time) string {
	expected := 2
	if command == "INCRBY" || command == "DECRBY" {
		expected = 3
	}
	if len(args) != expected {
		return resp.Error("wrong number of arguments for '" + strings.ToLower(command) + "' command")
	}
	delta := int64(1)
	if expected == 3 {
		var err error
		delta, err = parseInteger(args[2])
		if err != nil {
			return resp.Error("value is not an integer or out of range")
		}
	}
	if command == "DECR" || command == "DECRBY" {
		if delta == math.MinInt64 {
			return resp.Error("decrement would overflow")
		}
		delta = -delta
	}
	previous, exists := s.get(args[1], now)
	var current int64
	if exists {
		var err error
		current, err = parseInteger(previous.value)
		if err != nil {
			return resp.Error("value is not an integer or out of range")
		}
	}
	if (delta > 0 && current > math.MaxInt64-delta) ||
		(delta < 0 && current < math.MinInt64-delta) {
		return resp.Error("increment or decrement would overflow")
	}
	current += delta
	previous.value = strconv.FormatInt(current, 10)
	s.data[args[1]] = previous
	return resp.Integer(current)
}
