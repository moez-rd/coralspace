package launcher

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/moez-rd/coralspace/internal/run"
)

const (
	longestLine = 1 << 20
	// Of events, and of the log, in one batch. Written as JSON, a character of the log can take six bytes, and a report
	// has at most 8 MiB.
	batchSize = 512 << 10

	stdoutMark = "stdout: "
)

// What a run has written and serve does not have yet.
type output struct {
	mu     sync.Mutex
	masker masker

	line    []byte
	tooLong bool

	// The end of standard error that may be the start of a secret.
	tail string

	events     []run.Event
	eventBytes int
	// The last one. The others do not count, so a tool that writes many fills no memory.
	result   *run.Event
	log      strings.Builder
	logBytes int
	inLine   bool
}

type writer func([]byte)

func (w writer) Write(text []byte) (int, error) {
	w(text)
	return len(text), nil
}

func (o *output) stdout() io.Writer {
	return writer(func(text []byte) {
		o.mu.Lock()
		defer o.mu.Unlock()
		for len(text) > 0 {
			part, rest, ended := bytes.Cut(text, []byte("\n"))
			text = rest
			if len(o.line)+len(part) > longestLine {
				o.line, o.tooLong = nil, true
			}
			if !o.tooLong {
				o.line = append(o.line, part...)
			}
			if ended {
				o.endLine()
			}
		}
	})
}

func (o *output) stderr() io.Writer {
	return writer(func(text []byte) {
		o.mu.Lock()
		defer o.mu.Unlock()
		if o.logFull() {
			return
		}
		clean, rest := o.masker.maskStream(o.tail+string(text), false)
		o.tail = rest
		o.addLog(clean)
	})
}

// Once the run has ended: what it wrote last may not end with a line break.
func (o *output) end() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.addLog(o.masker.mask(o.tail))
	o.tail = ""
	o.endLine()
}

func (o *output) endLine() {
	line, tooLong := bytes.TrimSpace(o.line), o.tooLong
	o.line, o.tooLong = nil, false
	if tooLong {
		o.addStdout("(a line of more than 1 MiB, left out)")
		return
	}
	if len(line) == 0 {
		return
	}
	if name, ok := eventName(line); ok {
		var event bytes.Buffer
		_ = json.Compact(&event, o.masker.maskJSON(line))
		// A secret may be a part of what makes it an event.
		if _, ok := eventName(event.Bytes()); ok {
			o.addEvent(name, event.Bytes())
			return
		}
	}
	o.addStdout(o.masker.mask(string(line)))
}

func eventName(line []byte) (string, bool) {
	var said struct {
		Event *string `json:"event"`
	}
	if line[0] != '{' || json.Unmarshal(line, &said) != nil || said.Event == nil {
		return "", false
	}
	return *said.Event, true
}

func (o *output) addEvent(name string, text []byte) {
	event := run.Event{At: time.Now(), Event: bytes.ToValidUTF8(text, []byte("\uFFFD"))}
	if name == run.ResultEvent {
		o.result = &event
		return
	}
	// serve cuts the events too, and marks them when it gets more than it keeps.
	if o.eventBytes <= run.MostEvents {
		o.eventBytes += len(event.Event)
		o.events = append(o.events, event)
	}
}

func (o *output) addStdout(line string) {
	if o.inLine {
		o.addLog("\n")
	}
	o.addLog(stdoutMark + line + "\n")
}

func (o *output) addLog(text string) {
	if text == "" || o.logFull() {
		return
	}
	o.logBytes += len(text)
	o.log.WriteString(text)
	o.inLine = !strings.HasSuffix(text, "\n")
}

// serve cuts the log too, and marks it when it gets more than it keeps.
func (o *output) logFull() bool { return o.logBytes > run.MostLog }

// The next part, or false if there is nothing new.
func (o *output) take() (run.Batch, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var batch run.Batch
	size := 0
	for len(o.events) > 0 && (size == 0 || size+len(o.events[0].Event) <= batchSize) {
		size += len(o.events[0].Event)
		batch.Events = append(batch.Events, o.events[0])
		o.events = o.events[1:]
	}
	batch.Log = o.log.String()
	o.log.Reset()
	if len(batch.Log) > batchSize {
		end := batchSize
		for !utf8.RuneStart(batch.Log[end]) {
			end--
		}
		o.log.WriteString(batch.Log[end:])
		batch.Log = batch.Log[:end]
	}
	if size == 0 && o.result != nil {
		batch.Events = []run.Event{*o.result}
		o.result = nil
	}
	return batch, len(batch.Events) > 0 || batch.Log != ""
}
