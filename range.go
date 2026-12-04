package main

import "time"

func (s *Store) getrange(args []string, now time.Time) string {
	if len(args) != 4 {
		return failure("wrong number of arguments for 'getrange' command")
	}
	start, err := parseInteger(args[2])
	if err != nil {
		return failure("value is not an integer or out of range")
	}
	end, err := parseInteger(args[3])
	if err != nil {
		return failure("value is not an integer or out of range")
	}
	e, _ := s.get(args[1], now)
	length := int64(len(e.value))
	if start < 0 {
		start = max(length+start, 0)
	}
	if end < 0 {
		end = max(length+end, 0)
	}
	end = min(end, length-1)
	if length == 0 || start > end {
		return bulk("")
	}
	return bulk(e.value[start : end+1])
}
