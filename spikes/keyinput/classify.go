package main

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v3"
)

// Status is the outcome for one key in guided mode.
type Status string

const (
	StatusOK        Status = "OK"
	StatusMerged    Status = "MERGED"
	StatusMissing   Status = "MISSING"
	StatusNotTested Status = "NOT TESTED"
)

// expect describes the key we ask the owner to press.
type expect struct {
	Label string
	Hint  string
	Key   tcell.Key
	Str   string // for KeyRune: the character, lower case
	Mod   tcell.ModMask
}

// keyID is a normalised key identity, so that the different ways tcell v3
// reports the same physical key compare equal.
type keyID struct {
	key tcell.Key // KeyRune for any printable/letter key
	str string    // lower-cased text when key == KeyRune
	mod tcell.ModMask
}

const modMask = tcell.ModShift | tcell.ModCtrl | tcell.ModAlt | tcell.ModMeta

// normalize folds tcell's reporting variants into one form:
//   - legacy Ctrl+letter arrives as KeyCtrlA..KeyCtrlZ (with ModCtrl); advanced
//     protocols send KeyRune "a" + ModCtrl. Both become KeyRune "a" + Ctrl.
//   - legacy Shift+Tab arrives as KeyBacktab; advanced sends KeyTab+ModShift.
//     Both become KeyTab + Shift.
//   - the aggregate modifier bits are kept, left/right side bits dropped.
//   - letters are lower-cased (Ctrl+Shift+F may carry "F" or "f").
func normalize(k tcell.Key, str string, mod tcell.ModMask) keyID {
	mod &= modMask
	switch {
	case k >= tcell.KeyCtrlA && k <= tcell.KeyCtrlZ:
		return keyID{tcell.KeyRune, string(rune('a' + (k - tcell.KeyCtrlA))), mod | tcell.ModCtrl}
	case k == tcell.KeyBacktab:
		return keyID{tcell.KeyTab, "", mod | tcell.ModShift}
	case k == tcell.KeyRune:
		return keyID{tcell.KeyRune, strings.ToLower(str), mod}
	}
	return keyID{k, "", mod}
}

func normalizeEvent(ev *tcell.EventKey) keyID {
	return normalize(ev.Key(), ev.Str(), ev.Modifiers())
}

func (e expect) id() keyID { return normalize(e.Key, e.Str, e.Mod) }

// classify returns StatusOK if ev is the expected key, else StatusMerged
// (it arrived as some other key). MISSING is decided by the caller (timeout).
func classify(e expect, ev *tcell.EventKey) Status {
	if normalizeEvent(ev) == e.id() {
		return StatusOK
	}
	return StatusMerged
}

// describe renders what arrived, for the results table.
func describe(ev *tcell.EventKey) string {
	return fmt.Sprintf("%s (key=%d str=%q mods=%d)", ev.Name(), int(ev.Key()), ev.Str(), int(ev.Modifiers()))
}
