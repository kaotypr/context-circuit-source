package ws

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/goccy/go-yaml"
)

// Doc is a Markdown file whose YAML front matter the CLI owns and whose body
// the agent writes.
type Doc struct {
	Front []byte
	Body  string
}

// ReadDoc reads a Markdown file with optional front matter.
func ReadDoc(path string) (Doc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Doc{}, err
	}
	return ParseDoc(data)
}

// ParseDoc splits front matter from the body.
func ParseDoc(data []byte) (Doc, error) {
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(data, []byte("---\n")) {
		return Doc{Body: string(data)}, nil
	}
	rest := data[4:]
	end := bytes.Index(rest, []byte("\n---\n"))
	if end < 0 {
		if bytes.HasSuffix(rest, []byte("\n---")) {
			return Doc{Front: rest[:len(rest)-4]}, nil
		}
		return Doc{}, errors.New("front matter has no closing ---")
	}
	return Doc{Front: rest[:end+1], Body: string(rest[end+5:])}, nil
}

// Decode reads the front matter into v.
func (d Doc) Decode(v any) error {
	if len(bytes.TrimSpace(d.Front)) == 0 {
		return nil
	}
	if err := yaml.Unmarshal(d.Front, v); err != nil {
		return fmt.Errorf("front matter: %w", err)
	}
	return nil
}

// Encode renders front matter v and body.
func Encode(v any, body string) ([]byte, error) {
	front, err := yaml.MarshalWithOptions(v, yaml.IndentSequence(true))
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.WriteString("---\n")
	b.Write(front)
	b.WriteString("---\n")
	b.WriteString(body)
	return b.Bytes(), nil
}
