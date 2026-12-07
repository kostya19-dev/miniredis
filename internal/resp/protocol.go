package resp

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
)

const maxArguments = 1024
const maxRequestBytes = 4 << 20

// Requests may be RESP2 arrays of binary bulk strings or inline commands.
func ReadCommand(r *bufio.Reader) ([]string, error) {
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

func Simple(s string) string { return "+" + s + "\r\n" }
func Error(s string) string  { return "-ERR " + s + "\r\n" }
func Integer(n int64) string {
	var b strings.Builder
	b.Grow(24)
	writeNumber(&b, ':', n)
	return b.String()
}

func Bulk(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 16)
	WriteBulk(&b, s)
	return b.String()
}

func WriteBulk(b *strings.Builder, s string) {
	writeNumber(b, '$', int64(len(s)))
	b.WriteString(s)
	b.WriteString("\r\n")
}

func WriteArray(b *strings.Builder, n int) {
	writeNumber(b, '*', int64(n))
}

func writeNumber(b *strings.Builder, prefix byte, n int64) {
	var digits [20]byte
	b.WriteByte(prefix)
	b.Write(strconv.AppendInt(digits[:0], n, 10))
	b.WriteString("\r\n")
}

const NullBulk = "$-1\r\n"
