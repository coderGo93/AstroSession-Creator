package main

import "strings"

// dialog carries to the window what the engine says and asks.

type message struct{ Kind, Text string }

type option struct {
	N          int
	Text, Note string
}

// prompt is a question with everything that was said since the one before.
type prompt struct {
	About    string // the object
	Kind     string // see question
	Label    string
	Default  string
	Messages []message
	Options  []option
}

// exchange is a question already answered, which is not repeated.
type exchange struct{ asked, answer string }

// leftOut stops the planning of an object that the user prefers to skip. It is
// only raised by a question, and nothing is asked once files start to move.
type leftOut struct{}

type dialog struct {
	// answer shows a prompt and waits; ok is false to leave the object out.
	answer     func(prompt) (text string, ok bool)
	onProgress func(fraction float64, text string)

	messages []message // since the last question
	options  []option
	about    string
	topic    string
	position int
	answered map[string][]exchange // by topic, in order
}

// start begins a topic. Its questions get again the answers they had, in the
// same order, until one of them is different.
func (d *dialog) start(topic, about string) {
	d.topic, d.about, d.position = topic, about, 0
	d.messages, d.options = nil, nil
}

// forget makes every question be asked again.
func (d *dialog) forget() { d.answered = make(map[string][]exchange) }

func (d *dialog) say(kind, text string) {
	d.messages = append(d.messages, message{kind, colorCodes.ReplaceAllString(text, "")})
}

func (d *dialog) option(n int, text, note string) {
	d.options = append(d.options, option{n, text, note})
}

func (d *dialog) progress(fraction float64, text string) {
	if d.onProgress != nil {
		d.onProgress(fraction, text)
	}
}

const skipped = "\x00skip"

func (d *dialog) ask(q question) string {
	p := prompt{About: d.about, Kind: q.Kind, Label: colorCodes.ReplaceAllString(q.Label, ""), Default: q.Default, Messages: d.problems(), Options: d.options}
	d.messages, d.options = nil, nil

	var key strings.Builder
	key.WriteString(p.Kind + "\n" + p.Label)
	for _, m := range p.Messages {
		key.WriteString("\n" + m.Text)
	}
	for _, o := range p.Options {
		key.WriteString("\n" + o.Text + "\t" + o.Note)
	}
	known := d.answered[d.topic]
	var text string
	if d.position < len(known) && known[d.position].asked == key.String() {
		text = known[d.position].answer
	} else {
		ok := false
		if text, ok = d.answer(p); !ok {
			text = skipped
		}
		if d.answered == nil {
			d.forget()
		}
		d.answered[d.topic] = append(known[:d.position:d.position], exchange{key.String(), text})
	}
	d.position++
	if text == skipped {
		panic(leftOut{})
	}
	return text
}

// problems returns the warnings and errors since the last question.
func (d *dialog) problems() []message {
	var out []message
	for _, m := range d.messages {
		if m.Kind == "warning" || m.Kind == "error" {
			out = append(out, m)
		}
	}
	return out
}
