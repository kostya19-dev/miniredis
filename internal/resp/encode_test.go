package resp

import (
	"strings"
	"testing"
)

func TestEncoders(t *testing.T) {
	for _, test := range []struct{ got, want string }{
		{Simple("OK"), "+OK\r\n"},
		{Error("bad"), "-ERR bad\r\n"},
		{Integer(0), ":0\r\n"},
		{Integer(-9223372036854775808), ":-9223372036854775808\r\n"},
		{Bulk(""), "$0\r\n\r\n"},
		{Bulk("雪\r\n"), "$5\r\n雪\r\n\r\n"},
	} {
		if test.got != test.want {
			t.Fatalf("got %q, want %q", test.got, test.want)
		}
	}
}

func BenchmarkBulk(b *testing.B) {
	value := strings.Repeat("v", 64)
	b.ReportAllocs()
	for range b.N {
		Bulk(value)
	}
}

func BenchmarkInteger(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		Integer(1234567)
	}
}
