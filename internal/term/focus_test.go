package term

import (
	"testing"

	"github.com/gdamore/tcell/v3"

	"github.com/tilleti/pad/internal/term/api"
)

func TestFocusEvents(t *testing.T) {
	var c converter
	for _, focused := range []bool{true, false} {
		got := c.convert(tcell.NewEventFocus(focused))
		if got != (api.FocusEvent{Focused: focused}) {
			t.Errorf("focus %v converted to %#v", focused, got)
		}
	}
}
