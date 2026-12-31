package ws

import (
	"bufio"
	"bytes"
	"testing"
)

func frame(op byte, s string) []byte {
	raw := []byte{op, 128 | byte(len(s)), 1, 2, 3, 4}
	for i, b := range []byte(s) {
		raw = append(raw, b^byte(i%4+1))
	}
	return raw
}
func TestReadBudgetCoversFragments(t *testing.T) {
	for _, tc := range []struct {
		name      string
		data      []byte
		allowance int
		valid     bool
	}{
		{"valid", append(frame(1, "a"), frame(128, "b")...), 2, true},
		{"rate", append(frame(1, "a"), frame(128, "b")...), 1, false},
		{"oversize", append(frame(1, "a"), frame(128, "bc")...), 2, false},
		{"missing mask", []byte{129, 2, 97, 98}, 1, false},
		{"missing start", frame(128, "ab"), 1, false},
		{"nested start", append(frame(1, "a"), frame(129, "b")...), 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Conn{br: bufio.NewReader(bytes.NewReader(tc.data))}
			got, err := c.ReadText(2, func() bool { tc.allowance--; return tc.allowance >= 0 })
			if (err == nil) != tc.valid || (tc.valid && string(got) != "ab") {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
