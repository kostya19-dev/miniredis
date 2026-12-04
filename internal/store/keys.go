package store

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"miniredis/internal/resp"
)

func (s *Store) keys(pattern string, now time.Time) string {
	s.prune(now)
	matched := make([]string, 0)
	for key := range s.data {
		if globMatch(pattern, key) {
			matched = append(matched, key)
		}
	}
	sort.Strings(matched)
	var reply strings.Builder
	fmt.Fprintf(&reply, "*%d\r\n", len(matched))
	for _, key := range matched {
		reply.WriteString(resp.Bulk(key))
	}
	return reply.String()
}

func globMatch(pattern, value string) bool {
	for len(pattern) > 0 {
		switch pattern[0] {
		case '*':
			for len(pattern) > 1 && pattern[1] == '*' {
				pattern = pattern[1:]
			}
			if len(pattern) == 1 {
				return true
			}
			for i := 0; i <= len(value); i++ {
				if globMatch(pattern[1:], value[i:]) {
					return true
				}
			}
			return false
		case '?':
			if value == "" {
				return false
			}
			value = value[1:]
			pattern = pattern[1:]
		case '[':
			if value == "" {
				return false
			}
			matched, rest := matchClass(pattern[1:], value[0])
			if !matched {
				return false
			}
			value = value[1:]
			pattern = rest
		default:
			if pattern[0] == '\\' && len(pattern) > 1 {
				pattern = pattern[1:]
			}
			if value == "" || pattern[0] != value[0] {
				return false
			}
			value = value[1:]
			pattern = pattern[1:]
		}
	}
	return value == ""
}

func matchClass(pattern string, c byte) (bool, string) {
	negate := len(pattern) > 0 && pattern[0] == '^'
	if negate {
		pattern = pattern[1:]
	}
	matched := false
	for len(pattern) > 0 && pattern[0] != ']' {
		if pattern[0] == '\\' && len(pattern) > 1 {
			pattern = pattern[1:]
		}
		low := pattern[0]
		pattern = pattern[1:]
		high := low
		if len(pattern) > 1 && pattern[0] == '-' && pattern[1] != ']' {
			high = pattern[1]
			pattern = pattern[2:]
			if low > high {
				low, high = high, low
			}
		}
		if low <= c && c <= high {
			matched = true
		}
	}
	if len(pattern) > 0 {
		pattern = pattern[1:]
	}
	return matched != negate, pattern
}
