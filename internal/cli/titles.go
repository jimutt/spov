package cli

import (
	"golang.org/x/term"
)

// The bounds a title column is clipped to.
const (
	titleMin = 20
	titleMax = 60
)

// titleRoom is how many characters a table's last column, a title, may
// take: what the terminal's width leaves after the columns before it
// (each followed by the tabwriter's two spaces), between titleMin and
// titleMax; titleMax off a terminal.
//
// @decision(DL-250)
func (e *Env) titleRoom(rows [][]string) int {
	width := 0
	if e.stdoutIsTerminal() {
		if f, ok := e.Out.(interface{ Fd() uintptr }); ok {
			width, _, _ = term.GetSize(int(f.Fd()))
		}
	}
	if width <= 0 {
		return titleMax
	}
	var cols []int
	for _, r := range rows {
		for i, cell := range r {
			if i == len(cols) {
				cols = append(cols, 0)
			}
			cols[i] = max(cols[i], len([]rune(cell)))
		}
	}
	used := 0
	for _, w := range cols {
		used += w + 2
	}
	return min(max(width-used-1, titleMin), titleMax)
}

// titleCell is a title as a table shows it: one safe line, clipped.
//
// @decision(DL-250) @decision(DL-136)
func titleCell(title string, room int) string {
	if title == "" {
		return "-"
	}
	return firstLine(printableLine(title), room)
}
