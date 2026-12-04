package lifecycle

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const maxJSONBytes = 4 * 1024 * 1024

func readJSON(reader io.Reader, value any) error {
	data, err := io.ReadAll(io.LimitReader(reader, maxJSONBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxJSONBytes {
		return fmt.Errorf("JSON exceeds %d bytes", maxJSONBytes)
	}
	// encoding/json accepts duplicate keys. Reject these before decoding state.
	check := json.NewDecoder(bytes.NewReader(data))
	check.UseNumber()
	if err := checkKeys(check, 0); err != nil {
		return err
	}
	if _, err := check.Token(); err != io.EOF {
		return fmt.Errorf("expected one JSON document")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		// Decoding errors can contain input strings. Do not disclose them.
		return fmt.Errorf("unexpected fields or types in JSON")
	}
	return nil
}

func checkKeys(decoder *json.Decoder, depth int) error {
	if depth > 32 {
		return fmt.Errorf("JSON is nested too deeply")
	}
	token, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("invalid JSON syntax near byte %d", decoder.InputOffset())
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for decoder.More() {
		if delimiter == '{' {
			key, err := decoder.Token()
			text, ok := key.(string)
			if err != nil || !ok {
				return fmt.Errorf("invalid JSON object near byte %d", decoder.InputOffset())
			}
			name := strings.ToLower(text)
			if seen[name] {
				return fmt.Errorf("duplicate JSON key near byte %d", decoder.InputOffset())
			}
			seen[name] = true
		}
		if err := checkKeys(decoder, depth+1); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return fmt.Errorf("invalid JSON syntax near byte %d", decoder.InputOffset())
	}
	return nil
}
