package main

import (
	"strings"
	"time"
)

func (s *Store) setex(args []string, command string, now time.Time) string {
	name := strings.ToLower(command)
	if len(args) != 4 {
		return failure("wrong number of arguments for '" + name + "' command")
	}
	unit := time.Second
	if command == "PSETEX" {
		unit = time.Millisecond
	}
	duration, ok := expiry(args[2], unit)
	if !ok {
		return failure("invalid expire time in '" + name + "' command")
	}
	s.data[args[1]] = entry{value: args[3], expires: now.Add(duration)}
	return simple("OK")
}
