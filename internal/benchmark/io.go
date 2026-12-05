package benchmark

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
)

type inputError string

func (e inputError) Error() string { return string(e) }
func invalid(message string) error { return inputError(message) }

func decode(reader io.Reader, target any, limit int64) error {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(data)) > limit {
		return invalid("input exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return invalid("invalid JSON input")
	}
	if decoder.More() {
		return invalid("expected one JSON document")
	}
	return nil
}

func EncodeReport(report Report) ([]byte, error) {
	raw, err := json.MarshalIndent(RunFile{report}, "", "  ")
	if err != nil || len(raw) > maxReport {
		return nil, fmt.Errorf("benchmark report exceeds size limit")
	}
	return append(raw, '\n'), nil
}

func finiteNumber(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
