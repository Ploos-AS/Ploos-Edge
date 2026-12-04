package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const maxDepth = 48

var (
	yamlLine       = regexp.MustCompile(`line [0-9]+`)
	decimalInteger = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
	credential     = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://[^/\s?#]*@|-----BEGIN [A-Z ]*PRIVATE KEY-----|\b(authorization)\s*:\s*(basic|bearer)\s+\S|(^|[\s?&#;,])(pass(word|wd)?|pwd|secret|client[_-]?secret|api[_-]?key|access[_-]?token|token|private[_-]?key)\s*[:=]\s*\S|\b(gh[pousr]_[a-z0-9]{20,}|github_pat_[a-z0-9_]{20,}|xox[baprs]-[a-z0-9-]{10,}|AKIA[A-Z0-9]{16})\b)`)
)

func readYAML(reader io.Reader) (any, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("manifest exceeds %d bytes", maxBytes)
	}
	if !utf8.Valid(data) {
		return nil, errors.New("manifest must use UTF-8")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var node yaml.Node
	if err := decoder.Decode(&node); err != nil {
		return nil, yamlSyntaxError(err)
	}
	var extra yaml.Node
	switch err := decoder.Decode(&extra); {
	case err == nil:
		return nil, errors.New("expected exactly one YAML document")
	case !errors.Is(err, io.EOF):
		return nil, yamlSyntaxError(err)
	}
	if len(node.Content) != 1 {
		return nil, errors.New("expected one YAML document")
	}
	return readNode(node.Content[0], 0)
}

func yamlSyntaxError(err error) error {
	if errors.Is(err, io.EOF) {
		return errors.New("expected one YAML document")
	}
	// Some parser errors echo scalars. Preserve the location where available.
	if location := yamlLine.FindString(err.Error()); location != "" {
		return fmt.Errorf("invalid YAML syntax at %s", location)
	}
	return errors.New("invalid YAML syntax")
}

func readNode(node *yaml.Node, depth int) (any, error) {
	if depth > maxDepth {
		return nil, nodeError(node, "manifest is nested too deeply")
	}
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return nil, nodeError(node, "YAML anchors and aliases are not allowed")
	}
	switch node.Kind {
	case yaml.MappingNode:
		if node.ShortTag() != "!!map" {
			break
		}
		object := make(map[string]any, len(node.Content)/2)
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" || key.Anchor != "" || key.Value == "<<" {
				return nil, nodeError(key, "mapping keys must be plain strings without merge keys or anchors")
			}
			if credential.MatchString(key.Value) {
				return nil, nodeError(key, "possible embedded credential; declare a secret reference instead")
			}
			if _, exists := object[key.Value]; exists {
				return nil, nodeError(key, "duplicate mapping key")
			}
			value, err := readNode(node.Content[i+1], depth+1)
			if err != nil {
				return nil, err
			}
			object[key.Value] = value
		}
		return object, nil
	case yaml.SequenceNode:
		if node.ShortTag() != "!!seq" {
			break
		}
		items := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			item, err := readNode(child, depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	case yaml.ScalarNode:
		switch node.ShortTag() {
		case "!!str":
			if credential.MatchString(node.Value) {
				return nil, nodeError(node, "possible embedded credential; declare a secret reference instead")
			}
			return node.Value, nil
		case "!!int":
			if len(strings.TrimPrefix(node.Value, "-")) <= 15 && decimalInteger.MatchString(node.Value) {
				return json.Number(node.Value), nil
			}
			return nil, nodeError(node, "use decimal integers of at most 15 digits without separators or leading zeros")
		case "!!bool":
			if strings.EqualFold(node.Value, "true") || strings.EqualFold(node.Value, "false") {
				return strings.EqualFold(node.Value, "true"), nil
			}
		case "!!null":
			return nil, nil
		case "!!float":
			return nil, nodeError(node, "fractional numbers are not supported; quote string versions")
		}
	}
	return nil, nodeError(node, "unsupported YAML type; quote text that resembles a date or number")
}

func nodeError(node *yaml.Node, message string) error {
	return fmt.Errorf("line %d, column %d: %s", node.Line, node.Column, message)
}
