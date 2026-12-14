// Package terminalui coordinates interactive terminal prompts.
package terminalui

import (
	"os"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/mattn/go-runewidth"
	"golang.org/x/term"
)

// pageSize limits a Survey page based on the longest wrapped option. This
// leaves room for the question, help text and terminal cursor.
func pageSize(requested, width, height int, options []string) int {
	if requested <= 0 {
		requested = 7
	}
	if width <= 0 || height <= 0 {
		return requested
	}
	contentWidth := width - 4
	if contentWidth < 1 {
		contentWidth = 1
	}
	maxRows := 1
	for _, item := range options {
		rows := 0
		for _, line := range strings.Split(item, "\n") {
			n := runewidth.StringWidth(line)
			if n == 0 {
				rows++
			} else {
				rows += (n + contentWidth - 1) / contentWidth
			}
		}
		if rows > maxRows {
			maxRows = rows
		}
	}
	available := height - 5
	if available < 1 {
		available = 1
	}
	limit := available / maxRows
	if limit < 1 {
		limit = 1
	}
	if limit < requested {
		return limit
	}
	return requested
}

// AskOne sizes selection menus while keeping the normal terminal screen and scrollback.
func AskOne(prompt survey.Prompt, response interface{}, opts ...survey.AskOpt) error {
	interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	switch p := prompt.(type) {
	case *survey.Select:
		if interactive {
			w, h, err := term.GetSize(int(os.Stdout.Fd()))
			if err == nil {
				p.PageSize = pageSize(p.PageSize, w, h, p.Options)
			}
		}
	case *survey.MultiSelect:
		if interactive {
			w, h, err := term.GetSize(int(os.Stdout.Fd()))
			if err == nil {
				p.PageSize = pageSize(p.PageSize, w, h, p.Options)
			}
		}
	default:
		return survey.AskOne(prompt, response, opts...)
	}
	return survey.AskOne(prompt, response, opts...)
}
