package store

import (
	"strconv"
	"testing"
)

func BenchmarkGet(b *testing.B) {
	s := NewStore()
	s.Execute([]string{"SET", "key", "value"})
	args := []string{"GET", "key"}
	b.ReportAllocs()
	for range b.N {
		s.Execute(args)
	}
}

func BenchmarkMGet(b *testing.B) {
	s := NewStore()
	args := []string{"MGET"}
	for i := range 16 {
		key := "key" + strconv.Itoa(i)
		s.Execute([]string{"SET", key, "value"})
		args = append(args, key)
	}
	b.ReportAllocs()
	for range b.N {
		s.Execute(args)
	}
}
