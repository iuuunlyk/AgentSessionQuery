package cli

import (
	"io"
	"os"
	"strings"
	"sync"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	"golang.org/x/sys/windows"
)

const (
	ansiReset      = "\x1b[0m"
	ansiBold       = "\x1b[1m"
	ansiRed        = "\x1b[31m"
	ansiGreen      = "\x1b[32m"
	ansiYellow     = "\x1b[33m"
	ansiMagenta    = "\x1b[35m"
	ansiCyan       = "\x1b[36m"
	ansiDarkGray   = "\x1b[90m"
	ansiBrightBlue = "\x1b[94m"
	ansiBoldGreen  = "\x1b[1;32m"
	ansiBoldCyan   = "\x1b[1;36m"
)

var vtInitOnce sync.Once

func enableWindowsVT() {
	vtInitOnce.Do(func() {
		for _, stdHandle := range []uint32{windows.STD_OUTPUT_HANDLE, windows.STD_ERROR_HANDLE} {
			h, err := windows.GetStdHandle(stdHandle)
			if err != nil || h == 0 || h == windows.InvalidHandle {
				continue
			}
			var mode uint32
			if err := windows.GetConsoleMode(h, &mode); err != nil {
				continue
			}
			if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 {
				_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
			}
		}
	})
}

// useColor follows clig.dev + no-color.org conventions:
// color is enabled ONLY for real TTY writers when NO_COLOR is unset/empty.
func useColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if !isTerminal(w) {
		return false
	}
	enableWindowsVT()
	return true
}

// styler applies restrained ANSI-16 semantic colors when enabled, or returns plain text otherwise.
type styler struct {
	on bool
}

func newStyler(w io.Writer) styler {
	return styler{on: useColor(w)}
}

func (st styler) wrap(code, text string) string {
	if !st.on || text == "" || code == "" {
		return text
	}
	return code + text + ansiReset
}

func (st styler) muted(text string) string   { return st.wrap(ansiDarkGray, text) }
func (st styler) bold(text string) string    { return st.wrap(ansiBold, text) }
func (st styler) heading(text string) string { return st.wrap(ansiBoldCyan, text) }
func (st styler) key(text string) string     { return st.wrap(ansiDarkGray, text) }
func (st styler) accent(text string) string  { return st.wrap(ansiCyan, text) }
func (st styler) warn(text string) string    { return st.wrap(ansiYellow, text) }
func (st styler) adopted(text string) string { return st.wrap(ansiMagenta, text) }

// source colors concrete <entry>.<harness> labels by the 3 major entry categories
// defined in the v4.4 architecture spec (workbench=bright blue, shell=cyan, desktop app=yellow).
func (st styler) source(text string) string {
	if !st.on || text == "" {
		return text
	}
	switch model.SourceHost(strings.ToLower(strings.TrimSpace(text))) {
	case model.HostOrca, model.HostMira, model.HostT3, model.HostKettu:
		return st.wrap(ansiBrightBlue, text)
	case model.HostApp:
		return st.wrap(ansiYellow, text)
	case model.HostSh:
		return st.wrap(ansiCyan, text)
	default:
		return st.wrap(ansiCyan, text)
	}
}

func (st styler) status(text string) string {
	if !st.on || text == "" {
		return text
	}
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "running", "working":
		return st.wrap(ansiGreen, text)
	case "completed", "active":
		return st.wrap(ansiCyan, text)
	case "failed", "error":
		return st.wrap(ansiRed, text)
	case "cancelled", "canceled", "incomplete":
		return st.wrap(ansiYellow, text)
	case "idle", "-":
		return st.wrap(ansiDarkGray, text)
	default:
		return text
	}
}

func (st styler) badge(tag string) string {
	if !st.on || tag == "" {
		return tag
	}
	switch {
	case tag == "[当前]":
		return st.wrap(ansiBoldGreen, tag)
	case tag == "[已回退]":
		return st.wrap(ansiYellow, tag)
	case strings.Contains(tag, "->"):
		return st.wrap(ansiMagenta, tag)
	default:
		return st.wrap(ansiDarkGray, tag)
	}
}
