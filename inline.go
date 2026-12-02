package main

import (
	"bufio"
	"bytes"
	"errors"
)

func readInline(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return nil, errors.New("inline command too long")
	}
	if err != nil {
		return nil, err
	}
	line = bytes.TrimSuffix(line, []byte("\n"))
	line = bytes.TrimSuffix(line, []byte("\r"))
	if bytes.IndexByte(line, 0) >= 0 {
		return nil, errors.New("NUL in inline command; use an escape or RESP")
	}
	var args []string
	for i := 0; i < len(line); {
		if inlineSpace(line[i]) {
			i++
			continue
		}
		if len(args) == maxArguments {
			return nil, errors.New("too many arguments")
		}
		var value []byte
		var quote byte
		for i < len(line) {
			c := line[i]
			i++
			if quote == 0 {
				if inlineSpace(c) {
					break
				}
				if c == '\'' || c == '"' {
					quote = c
					continue
				}
			} else if c == quote {
				if i < len(line) && !inlineSpace(line[i]) {
					return nil, errors.New("expected space after closing quote")
				}
				quote = 0
				break
			} else if c == '\\' && i < len(line) {
				if quote == '\'' && line[i] == '\'' {
					c = line[i]
					i++
				} else if quote == '"' {
					c = line[i]
					i++
					if c == 'x' && i+1 < len(line) {
						hi, hiOK := hexDigit(line[i])
						lo, loOK := hexDigit(line[i+1])
						if hiOK && loOK {
							value = append(value, hi<<4|lo)
							i += 2
							continue
						}
					}
					switch c {
					case 'n':
						c = '\n'
					case 'r':
						c = '\r'
					case 't':
						c = '\t'
					case 'b':
						c = '\b'
					case 'a':
						c = '\a'
					}
				}
			}
			value = append(value, c)
		}
		if quote != 0 {
			return nil, errors.New("unterminated quote")
		}
		args = append(args, string(value))
	}
	return args, nil
}

// Inline syntax uses ASCII whitespace; UTF-8 bytes belong to the value.
func inlineSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\v' || c == '\f'
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
