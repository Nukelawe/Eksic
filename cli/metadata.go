package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

type fileReader func(string) ([]byte, error)

// readMetadata loads a JSON object from a file or, for "-", from stdin.
// Only JSON syntax and an object root are checked; tag/field rules come later.
func readMetadata(
	filename string,
	stdin io.Reader,
	readFile fileReader,
) (json.RawMessage, error) {
	if filename == "" {
		return json.RawMessage("{}"), nil
	}
	var data []byte
	var err error
	if filename == "-" {
		data, err = io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("reading metadata from stdin: %w", err)
		}
	} else {
		data, err = readFile(filename)
		if err != nil {
			return nil, fmt.Errorf("reading metadata file %q: %w", filename, err)
		}
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, fmt.Errorf("decoding metadata as a JSON object: %w", err)
	}
	if object == nil {
		return nil, fmt.Errorf("metadata must be a JSON object, not null")
	}
	return json.RawMessage(data), nil
}
