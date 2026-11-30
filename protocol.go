package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxArguments = 1024
const maxRequestBytes = 4 << 20

// Requests are RESP2 arrays of bulk strings. No strings.Fields: values are binary.
func readCommand(r *bufio.Reader) ([]string, error) {
	for {
		prefix, err := r.Peek(1)
		if err != nil {
			return nil, err
		}
		if prefix[0] == '*' {
			break
		}
		args, err := readInline(r)
		if err != nil || len(args) > 0 {
			return args, err
		}
	}
	n, err := readLength(r, '*', maxArguments)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errors.New("empty command")
	}
	args := make([]string, n)
	total := 0
	for i := range args {
		size, err := readLength(r, '$', maxRequestBytes)
		if err != nil {
			return nil, err
		}
		total += size
		if total > maxRequestBytes {
			return nil, errors.New("request exceeds 4 MiB")
		}
		b := make([]byte, size+2)
		if _, err = io.ReadFull(r, b); err != nil {
			return nil, err
		}
		if b[size] != '\r' || b[size+1] != '\n' {
			return nil, errors.New("missing CRLF")
		}
		args[i] = string(b[:size])
	}
	return args, nil
}

func readInline(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return nil, errors.New("inline command too long")
	}
	if err != nil {
		return nil, err
	}
	args := strings.Fields(string(line))
	if len(args) > maxArguments {
		return nil, errors.New("too many arguments")
	}
	return args, nil
}

func readLength(r *bufio.Reader, prefix byte, maximum int) (int, error) {
	// Bound header allocation even if the client never sends a newline.
	line, err := r.ReadSlice('\n')
	if err != nil {
		return 0, err
	}
	if len(line) < 4 || len(line) > 32 || line[0] != prefix || line[len(line)-2] != '\r' {
		return 0, errors.New("invalid RESP header")
	}
	digits := line[1 : len(line)-2]
	for _, b := range digits {
		if b < '0' || b > '9' {
			return 0, errors.New("invalid length")
		}
	}
	n, err := strconv.Atoi(string(digits))
	if err != nil || n > maximum {
		return 0, errors.New("length out of range")
	}
	return n, nil
}

func simple(s string) string  { return "+" + s + "\r\n" }
func failure(s string) string { return "-ERR " + s + "\r\n" }
func integer(n int64) string  { return fmt.Sprintf(":%d\r\n", n) }
func bulk(s string) string    { return fmt.Sprintf("$%d\r\n%s\r\n", len(s), s) }

const nullBulk = "$-1\r\n"
