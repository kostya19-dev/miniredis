package store

import (
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"miniredis/internal/resp"
)

const maxValueBytes = 64 << 20

type entry struct {
	value   string
	expires time.Time
}
type Store struct {
	snapshotPath string
	mu           sync.Mutex
	data         map[string]entry
	now          func() time.Time
	saved        bool
	savedDigest  [32]byte
}

func NewStore() *Store { return &Store{data: make(map[string]entry), now: time.Now} }

func (s *Store) get(key string, now time.Time) (entry, bool) {
	e, ok := s.data[key]
	if ok && !e.expires.IsZero() && !now.Before(e.expires) {
		delete(s.data, key)
		return entry{}, false
	}
	return e, ok
}
func (s *Store) prune(now time.Time) {
	for key := range s.data {
		s.get(key, now)
	}
}
func (s *Store) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(s.now())
}
func parseInteger(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	// Redis accepts canonical decimal strings; "+1" and "01" are not integers.
	if err == nil && strconv.FormatInt(n, 10) != value {
		return 0, strconv.ErrSyntax
	}
	return n, err
}
func expiry(value string, unit time.Duration) (time.Duration, bool) {
	n, err := parseInteger(value)
	if err != nil || n <= 0 || n > math.MaxInt64/int64(unit) {
		return 0, false
	}
	return time.Duration(n) * unit, true
}

// One lock per command makes read/modify/write commands atomic across clients.
func (s *Store) Execute(args []string) string {
	if len(args) > 0 && strings.EqualFold(args[0], "SAVE") {
		if len(args) != 1 {
			return resp.Error("wrong number of arguments for 'save' command")
		}
		if err := s.Save(); err != nil {
			log.Printf("SAVE failed: %v", err)
			return resp.Error("snapshot save failed; check server logs")
		}
		return resp.Simple("OK")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(args) == 0 {
		return resp.Error("empty command")
	}
	now := s.now()
	cmd := strings.ToUpper(args[0])
	arity := func() string {
		return resp.Error("wrong number of arguments for '" + strings.ToLower(cmd) + "' command")
	}
	switch cmd {
	case "PING":
		if len(args) == 1 {
			return resp.Simple("PONG")
		}
		if len(args) == 2 {
			return resp.Bulk(args[1])
		}
		return arity()
	case "ECHO":
		if len(args) != 2 {
			return arity()
		}
		return resp.Bulk(args[1])
	case "SET":
		return s.set(args, now)
	case "SETEX", "PSETEX":
		return s.setex(args, cmd, now)
	case "SETNX":
		if len(args) != 3 {
			return arity()
		}
		if _, ok := s.get(args[1], now); ok {
			return resp.Integer(0)
		}
		s.data[args[1]] = entry{value: args[2]}
		return resp.Integer(1)
	case "MSET":
		if len(args) < 3 || len(args)%2 != 1 {
			return arity()
		}
		for i := 1; i < len(args); i += 2 {
			s.data[args[i]] = entry{value: args[i+1]}
		}
		return resp.Simple("OK")
	case "MSETNX":
		if len(args) < 3 || len(args)%2 != 1 {
			return arity()
		}
		for i := 1; i < len(args); i += 2 {
			if _, ok := s.get(args[i], now); ok {
				return resp.Integer(0)
			}
		}
		for i := 1; i < len(args); i += 2 {
			s.data[args[i]] = entry{value: args[i+1]}
		}
		return resp.Integer(1)
	case "MGET":
		if len(args) < 2 {
			return arity()
		}
		var result strings.Builder
		fmt.Fprintf(&result, "*%d\r\n", len(args)-1)
		for _, key := range args[1:] {
			e, ok := s.get(key, now)
			if ok {
				result.WriteString(resp.Bulk(e.value))
			} else {
				result.WriteString(resp.NullBulk)
			}
		}
		return result.String()
	case "GETEX":
		return s.getex(args, now)
	case "GET", "GETDEL":
		if len(args) != 2 {
			return arity()
		}
		e, ok := s.get(args[1], now)
		if !ok {
			return resp.NullBulk
		}
		if cmd == "GETDEL" {
			delete(s.data, args[1])
		}
		return resp.Bulk(e.value)
	case "DEL", "UNLINK", "EXISTS":
		if len(args) < 2 {
			return arity()
		}
		var n int64
		for _, key := range args[1:] {
			if _, ok := s.get(key, now); ok {
				n++
				if cmd != "EXISTS" {
					delete(s.data, key)
				}
			}
		}
		return resp.Integer(n)
	case "INCR", "DECR", "INCRBY", "DECRBY":
		return s.increment(args, cmd, now)
	case "RENAME", "RENAMENX":
		if len(args) != 3 {
			return arity()
		}
		e, ok := s.get(args[1], now)
		if !ok {
			return resp.Error("no such key")
		}
		if cmd == "RENAMENX" {
			if _, taken := s.get(args[2], now); taken {
				return resp.Integer(0)
			}
		}
		delete(s.data, args[1])
		s.data[args[2]] = e
		if cmd == "RENAMENX" {
			return resp.Integer(1)
		}
		return resp.Simple("OK")
	case "TYPE":
		if len(args) != 2 {
			return arity()
		}
		if _, ok := s.get(args[1], now); ok {
			return resp.Simple("string")
		}
		return resp.Simple("none")
	case "STRLEN":
		if len(args) != 2 {
			return arity()
		}
		e, ok := s.get(args[1], now)
		if !ok {
			return resp.Integer(0)
		}
		return resp.Integer(int64(len(e.value)))
	case "GETRANGE":
		return s.getrange(args, now)
	case "SETRANGE":
		return s.setrange(args, now)
	case "APPEND":
		if len(args) != 3 {
			return arity()
		}
		e, _ := s.get(args[1], now)
		if len(e.value)+len(args[2]) > maxValueBytes {
			return resp.Error("string exceeds maximum allowed size")
		}
		e.value += args[2]
		s.data[args[1]] = e
		return resp.Integer(int64(len(e.value)))
	case "EXPIRE", "PEXPIRE":
		if len(args) != 3 {
			return arity()
		}
		unit := time.Second
		if cmd == "PEXPIRE" {
			unit = time.Millisecond
		}
		n, err := parseInteger(args[2])
		if err != nil || n > math.MaxInt64/int64(unit) {
			return resp.Error("value is not an integer or out of range")
		}
		e, ok := s.get(args[1], now)
		if !ok {
			return resp.Integer(0)
		}
		if n <= 0 {
			delete(s.data, args[1])
		} else {
			e.expires = now.Add(time.Duration(n) * unit)
			s.data[args[1]] = e
		}
		return resp.Integer(1)
	case "EXPIREAT", "PEXPIREAT":
		return s.expireAt(args, cmd, now)
	case "TTL", "PTTL":
		if len(args) != 2 {
			return arity()
		}
		e, ok := s.get(args[1], now)
		if !ok {
			return resp.Integer(-2)
		}
		if e.expires.IsZero() {
			return resp.Integer(-1)
		}
		remaining := e.expires.UnixMilli() - now.UnixMilli()
		if cmd == "TTL" {
			remaining = (remaining + 500) / 1000
		}
		return resp.Integer(remaining)
	case "EXPIRETIME", "PEXPIRETIME":
		if len(args) != 2 {
			return arity()
		}
		e, ok := s.get(args[1], now)
		switch {
		case !ok:
			return resp.Integer(-2)
		case e.expires.IsZero():
			return resp.Integer(-1)
		case cmd == "EXPIRETIME":
			return resp.Integer(e.expires.Unix())
		}
		return resp.Integer(e.expires.UnixMilli())
	case "PERSIST":
		if len(args) != 2 {
			return arity()
		}
		e, ok := s.get(args[1], now)
		if !ok || e.expires.IsZero() {
			return resp.Integer(0)
		}
		e.expires = time.Time{}
		s.data[args[1]] = e
		return resp.Integer(1)
	case "KEYS":
		if len(args) != 2 {
			return arity()
		}
		return s.keys(args[1], now)
	case "FLUSHDB", "FLUSHALL":
		if len(args) > 2 || len(args) == 2 && !strings.EqualFold(args[1], "SYNC") && !strings.EqualFold(args[1], "ASYNC") {
			return resp.Error("syntax error")
		}
		clear(s.data)
		return resp.Simple("OK")
	case "DBSIZE":
		if len(args) != 1 {
			return arity()
		}
		s.prune(now)
		return resp.Integer(int64(len(s.data)))
	default:
		// Do not echo untrusted bytes into a simple RESP error.
		return resp.Error("unknown command")
	}
}
