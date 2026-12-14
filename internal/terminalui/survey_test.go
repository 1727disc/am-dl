package terminalui

import (
	"strings"
	"testing"
)

func TestPageSizeFitsWrappedEntries(t *testing.T) {
	cases := []struct {
		name                     string
		requested, width, height int
		items                    []string
		want                     int
	}{
		{"short entries", 15, 80, 24, []string{"short"}, 15},
		{"long entries", 15, 40, 20, []string{strings.Repeat("x", 70)}, 7},
		{"small terminal", 15, 30, 6, []string{"item"}, 1},
		{"unknown dimensions", 15, 0, 0, []string{"item"}, 15},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pageSize(tc.requested, tc.width, tc.height, tc.items); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
