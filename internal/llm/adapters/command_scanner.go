package adapters

import (
	"encoding/json"
)

// commandScanner reads a streamed JSON object and reports its top-level
// `command` string once. It stays silent when an earlier field shows that the
// response asks a question or inspects context instead of proposing a command.
type commandScanner struct {
	notify func(command string)

	depth    int
	inString bool
	escaped  bool
	inValue  bool
	key      string
	raw      []byte
}

func (s *commandScanner) write(chunk string) {
	for index := 0; index < len(chunk) && s.notify != nil; index++ {
		s.step(chunk[index])
	}
}

func (s *commandScanner) step(c byte) {
	if s.inString {
		if s.depth == 1 {
			s.raw = append(s.raw, c)
		}
		switch {
		case s.escaped:
			s.escaped = false
		case c == '\\':
			s.escaped = true
		case c == '"':
			s.inString = false
			if s.depth == 1 {
				s.endString()
			}
		}
		return
	}
	switch c {
	case '"':
		if s.depth > 0 {
			s.inString = true
			s.raw = append(s.raw[:0], c)
		}
	case '{', '[':
		s.depth++
	case '}', ']':
		s.depth--
		if s.depth <= 0 {
			s.notify = nil
		}
	case ':':
		s.inValue = s.inValue || s.depth == 1
	case ',':
		if s.depth == 1 {
			s.inValue = false
		}
	}
}

func (s *commandScanner) endString() {
	var value string
	if json.Unmarshal(s.raw, &value) != nil {
		s.notify = nil
		return
	}
	if !s.inValue {
		s.key = value
		return
	}
	switch s.key {
	case "command":
		notify := s.notify
		s.notify = nil
		notify(value)
	case "clarificationQuestion":
		if value != "" {
			s.notify = nil
		}
	case "kind":
		if value != "command" {
			s.notify = nil
		}
	}
}
