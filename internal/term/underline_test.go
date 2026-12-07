package term

import (
	"testing"

	"github.com/gdamore/tcell/v3"

	"github.com/tilleti/pad/internal/term/api"
)

func TestToTcellUnderline(t *testing.T) {
	cases := []struct {
		u    api.Underline
		want tcell.UnderlineStyle
	}{
		{api.UnderNone, tcell.UnderlineStyleNone},
		{api.UnderError, tcell.UnderlineStyleCurly},
		{api.UnderWarning, tcell.UnderlineStyleCurly},
		{api.UnderInfo, tcell.UnderlineStyleCurly},
		{api.UnderSpell, tcell.UnderlineStyleSolid},
	}
	for _, c := range cases {
		st := toTcell(api.StyleKeyword.WithUnder(c.u))
		if st.GetUnderlineStyle() != c.want {
			t.Errorf("underline %d: got style %v, want %v", c.u, st.GetUnderlineStyle(), c.want)
		}
		if st.GetForeground() != tcell.ColorPurple {
			t.Errorf("underline %d lost the base colour", c.u)
		}
	}
	if toTcell(api.StyleDefault.WithUnder(api.UnderError)).GetUnderlineColor() != tcell.ColorRed {
		t.Error("errors are underlined in red")
	}
	m := api.StyleMatch.WithUnder(api.UnderWarning)
	if m.Base() != api.StyleMatch || m.Under() != api.UnderWarning {
		t.Error("Base and Under must round-trip")
	}
}
