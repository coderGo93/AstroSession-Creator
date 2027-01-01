package main

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Everything the user sees goes through this file, so that it looks the same.

// question is something that only the user can decide.
type question struct {
	Kind    string // "text", "yesno", "one" or "several" of the options shown before
	Label   string
	Default string // the numbers used with Enter
}

// front replaces the terminal when the program runs in a window. What is not
// said through it (panels and steps) has its own place there.
type front interface {
	say(kind, text string) // kind is "ok", "warning", "error" or "note"
	option(n int, text, note string)
	ask(q question) string
	progress(fraction float64, text string) // fraction is negative if unknown
}

// screen is nil in the terminal.
var screen front

// say sends a message to the window; false means that there is none.
func say(kind, format string, args []any) bool {
	if screen == nil {
		return false
	}
	screen.say(kind, fmt.Sprintf(format, args...))
	return true
}

type style string

const (
	bold   style = "1"
	dim    style = "2"
	red    style = "31"
	green  style = "32"
	yellow style = "33"
	accent style = "36"
)

const ruleWidth = 56

// useColor is false when the output is a file or the user opted out.
var useColor = func() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 &&
		os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && prepareConsole()
}()

func paint(s style, text string) string {
	if !useColor || text == "" {
		return text
	}
	return "\x1b[" + string(s) + "m" + text + "\x1b[0m"
}

const panelWidth = 74 // fits in an 80 column window

var colorCodes = regexp.MustCompile("\x1b\\[[0-9;]*m")

// width counts what is seen of a text, without the color codes.
func width(text string) int { return utf8.RuneCountInString(colorCodes.ReplaceAllString(text, "")) }

// clip shortens a plain text.
func clip(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

// showPanel draws a box with the title at the left of the border and the note
// at the right. A line that does not fit loses its colors and its end.
func showPanel(title, note string, lines []string) {
	edge := func(s string) string { return paint(accent, s) }
	title = clip(title, panelWidth-8-width(note))
	rule := strings.Repeat("─", max(panelWidth-7-width(title)-width(note), 1))
	end := " " + paint(dim, note) + " "
	if note == "" {
		end = "──"
	}
	fmt.Printf("  %s %s %s%s%s\n", edge("╭─"), paint(bold, title), edge(rule), end, edge("╮"))
	for _, line := range lines {
		if width(line) > panelWidth-4 {
			line = clip(colorCodes.ReplaceAllString(line, ""), panelWidth-4)
		}
		fmt.Printf("  %s %s%s %s\n", edge("│"), line, strings.Repeat(" ", panelWidth-4-width(line)), edge("│"))
	}
	fmt.Printf("  %s\n", edge("╰"+strings.Repeat("─", panelWidth-2)+"╯"))
}

// gauge is a bar with the given fraction filled; anything above zero shows.
func gauge(fraction float64, size int) string {
	filled := min(int(fraction*float64(size)+0.5), size)
	if fraction > 0 {
		filled = max(filled, 1)
	}
	return paint(accent, strings.Repeat("█", filled)) + paint(dim, strings.Repeat("░", size-filled))
}

func showTitle(title, subtitle string) {
	fmt.Println()
	showPanel("✦ "+title, "", []string{paint(dim, subtitle)})
}

var steps = []string{"Photos", "Night", "Object", "Logs", "Preview"}

// showStep starts one of the steps, showing which ones are done.
func showStep(name, note string) {
	parts := make([]string, len(steps))
	done := true
	for i, s := range steps {
		switch {
		case s == name:
			parts[i], done = paint(accent, "●")+" "+paint(bold, s), false
		case done:
			parts[i] = paint(green, "✓") + " " + s
		default:
			parts[i] = paint(dim, "○ "+s)
		}
	}
	fmt.Printf("\n  %s\n", strings.Join(parts, paint(dim, " ── ")))
	if note != "" {
		fmt.Printf("  %s\n", paint(dim, note))
	}
	fmt.Println()
}

func showSection(title, note string) {
	fmt.Printf("\n  %s", paint(bold, title))
	if note != "" {
		fmt.Printf("  %s", paint(dim, note))
	}
	fmt.Printf("\n  %s\n", paint(dim, strings.Repeat("─", ruleWidth)))
}

func showOK(format string, args ...any) {
	if say("ok", format, args) {
		return
	}
	fmt.Printf("  %s %s\n", paint(green, "✓"), fmt.Sprintf(format, args...))
}

func showWarning(format string, args ...any) {
	if say("warning", format, args) {
		return
	}
	fmt.Printf("  %s %s\n", paint(yellow, "!"), fmt.Sprintf(format, args...))
}

func showError(format string, args ...any) {
	if say("error", format, args) {
		return
	}
	fmt.Printf("  %s %s\n", paint(red, "✗"), fmt.Sprintf(format, args...))
}

func showNote(format string, args ...any) {
	if say("note", format, args) {
		return
	}
	fmt.Printf("    %s\n", paint(dim, fmt.Sprintf(format, args...)))
}

// showSome lists the first items, so that a long list does not hide the rest.
func showSome(items []string) {
	for i, item := range items {
		if i == 5 {
			showNote("... and %d more", len(items)-5)
			return
		}
		showNote("%s", item)
	}
}

func ask(reader *bufio.Reader, label string) string {
	return askQuestion(reader, question{Kind: "text", Label: label})
}

func askQuestion(reader *bufio.Reader, q question) string {
	if screen != nil {
		return screen.ask(q)
	}
	label := q.Label
	if q.Default != "" {
		label += " " + paint(dim, "[Enter: "+q.Default+"]")
	}
	fmt.Printf("  %s %s ", label, paint(accent, "›"))
	return readInput(reader)
}

// confirm asks a yes or no question; only an explicit yes counts.
func confirm(reader *bufio.Reader, question string) bool {
	if screen != nil {
		return screen.ask(newYesNo(question)) == "y"
	}
	switch strings.ToLower(ask(reader, paint(bold, question)+" "+paint(dim, "y/N"))) {
	case "y", "yes", "s", "si", "sí":
		return true
	}
	return false
}

func newYesNo(label string) question { return question{Kind: "yesno", Label: label} }

func showOption(n int, text, note string) {
	if screen != nil {
		screen.option(n, text, note)
		return
	}
	fmt.Printf("    %s  %s", paint(accent, strconv.Itoa(n)), text)
	if note != "" {
		fmt.Printf("  %s", paint(dim, note))
	}
	fmt.Println()
}

// askOption asks for a number from 1 to last until it gets one.
func askOption(reader *bufio.Reader, last int) int {
	for {
		n, err := strconv.Atoi(askQuestion(reader, question{Kind: "one", Label: fmt.Sprintf("Choose 1-%d", last)}))
		if err == nil && n >= 1 && n <= last {
			return n
		}
		showError("Type a number from 1 to %d", last)
	}
}

// liveLine is a line that updates in place. It is not shown when the output is
// not a terminal.
type liveLine struct {
	start, last time.Time
}

func newLiveLine() *liveLine { return &liveLine{start: time.Now()} }

const liveWidth = 76

// show replaces the line, at most ten times per second. text must be plain and
// bar, the fraction done, is negative when the total is unknown.
func (l *liveLine) show(bar float64, text string) {
	if (!useColor && screen == nil) || time.Since(l.last) < 100*time.Millisecond {
		return
	}
	l.last = time.Now()
	if screen != nil {
		screen.progress(bar, text)
		return
	}
	const width = 24
	head, used := paint(accent, spinner(time.Since(l.start))), 1
	if bar >= 0 {
		filled := int(min(bar, 1) * width)
		head = paint(accent, strings.Repeat("━", filled)) + paint(dim, strings.Repeat("─", width-filled)) +
			paint(bold, fmt.Sprintf(" %3.0f%%", min(bar, 1)*100))
		used = width + 5
	}
	runes := []rune(text)
	if room := liveWidth - used - 5; len(runes) > room {
		runes = runes[:room]
	}
	fmt.Printf("\r\x1b[K  %s  %s", head, paint(dim, string(runes)))
}

func (l *liveLine) clear() {
	if useColor && screen == nil {
		fmt.Print("\r\x1b[K")
	}
}

func spinner(elapsed time.Duration) string {
	frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	return string(frames[int(elapsed/(100*time.Millisecond))%len(frames)])
}

// transferText describes a transfer: files, speed and time left.
func transferText(file, files int, done, total int64, elapsed time.Duration) string {
	text := fmt.Sprintf("%d/%d files", file, files)
	if done > 0 && elapsed > time.Second {
		speed := float64(done) / elapsed.Seconds()
		left := time.Duration(float64(total-done) / speed * float64(time.Second))
		text += fmt.Sprintf(" · %s/s · %s left", formatSize(int64(speed)), formatTime(left))
	}
	return text
}

func formatTime(d time.Duration) string {
	d = max(d, 0).Round(time.Second)
	if d >= time.Minute {
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func formatSize(bytes int64) string {
	if bytes >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(bytes)/1e9)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/1e6)
}
