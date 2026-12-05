package ui

import (
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

// countRows counts the screen rows containing s, and returns the first one.
func countRows(rows []string, s string) (n int, first string) {
	for _, r := range rows {
		if strings.Contains(r, s) {
			if n == 0 {
				first = r
			}
			n++
		}
	}
	return n, first
}

func TestPoolIndicatorNonDefault(t *testing.T) {
	e := newAppEnv(t)
	e.a.SetPoolName("work-pool")
	e.typ("hello")

	title, sets := e.sc.Title()
	if title != "PAD — hello · work-pool" {
		t.Fatalf("title = %q", title)
	}
	if sets != 1 {
		t.Errorf("SetTitle called %d times after one draw, want 1", sets)
	}
	if n, row := countRows(e.rows(), "[work-pool]"); n != 1 {
		t.Errorf("marker on %d rows, want 1: %q", n, row)
	}
}

func TestPoolIndicatorDefaultHasNoMarker(t *testing.T) {
	e := newAppEnv(t)
	e.typ("hello")

	title, _ := e.sc.Title()
	if title != "PAD — hello" {
		t.Fatalf("title = %q, want no pool suffix", title)
	}
	if n, _ := countRows(e.rows(), "["); n != 0 {
		t.Errorf("default pool shows a bracket on the status line: %q", e.rows())
	}
}

func TestPoolTitleFollowsActiveTab(t *testing.T) {
	e := newAppEnv(t)
	e.a.SetPoolName("work-pool")
	e.typ("alpha")
	e.send(ctrlKey("n"))
	e.typ("beta")
	if title, _ := e.sc.Title(); title != "PAD — beta · work-pool" {
		t.Fatalf("after new tab: title = %q", title)
	}

	_, before := e.sc.Title()
	e.send(altKey("1"))
	title, after := e.sc.Title()
	if title != "PAD — alpha · work-pool" {
		t.Fatalf("after Alt+1: title = %q", title)
	}
	if after != before+1 {
		t.Errorf("SetTitle calls went %d -> %d, want exactly one more", before, after)
	}

	// Frames with no change send nothing to the terminal.
	e.send(api.ResizeEvent{})
	e.send(api.ResizeEvent{})
	if _, again := e.sc.Title(); again != after {
		t.Errorf("unchanged frames called SetTitle: %d -> %d", after, again)
	}
}

func TestPoolMarkerOnlyInFocusedPane(t *testing.T) {
	e := newAppEnv(t)
	e.a.SetPoolName("work-pool")
	e.typ("left")
	e.a.RunCommand("view.split-right")
	e.send(api.ResizeEvent{})

	if n, row := countRows(e.rows(), "[work-pool]"); n != 1 {
		t.Fatalf("marker on %d rows, want 1 (focused pane only): %q", n, row)
	}
	// The focused pane is the right-hand one after a split, so the marker must
	// sit to the right of the divider on its status row.
	_, row := countRows(e.rows(), "[work-pool]")
	runes := []rune(row)
	marker := strings.Index(row, "[work-pool]")
	divider := -1
	for i, r := range runes {
		if r == '│' {
			divider = i
			break
		}
	}
	if divider < 0 || len([]rune(row[:marker])) <= divider {
		t.Errorf("marker is not in the focused (right) pane: %q", row)
	}
}
