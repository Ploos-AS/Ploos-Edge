// Package manifest validates Ploos Edge module declarations without opening
// referenced artifacts or accessing the network.
package manifest

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

const (
	schemaVersion = "0.1"
	schemaID      = "https://schemas.ploos.invalid/edge/module-v0.1.schema.json"
	maxBytes      = 256 * 1024
)

//go:embed module-v0.1.schema.json
var schemaDocument string

var loadSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	document, err := jsonschema.UnmarshalJSON(strings.NewReader(schemaDocument))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(embeddedOnly{})
	if err := compiler.AddResource(schemaID, document); err != nil {
		return nil, err
	}
	return compiler.Compile(schemaID)
})

type embeddedOnly struct{}

func (embeddedOnly) Load(string) (any, error) {
	return nil, errors.New("external schema resolution is disabled")
}

// Result identifies the validated declaration and its distribution status.
type Result struct {
	ID      string
	Version string
	Status  string
}

// Document contains the metadata and full JSON of a validated manifest.
type Document struct {
	Result
	JSON json.RawMessage
}

// Validate reads and validates one YAML manifest.
func Validate(reader io.Reader) (Result, error) {
	document, err := Parse(reader)
	return document.Result, err
}

// Parse validates one YAML manifest and retains its complete JSON representation.
func Parse(reader io.Reader) (Document, error) {
	document, err := readYAML(reader)
	if err != nil {
		return Document{}, err
	}
	object, ok := document.(map[string]any)
	if !ok {
		return Document{}, errors.New("manifest must be a YAML mapping")
	}
	version, ok := object["schemaVersion"]
	if !ok {
		return Document{}, errors.New("/schemaVersion: required")
	}
	if version != schemaVersion {
		return Document{}, fmt.Errorf("/schemaVersion: unsupported version; expected the string %q", schemaVersion)
	}

	schema, err := loadSchema()
	if err != nil {
		return Document{}, fmt.Errorf("load embedded schema: %w", err)
	}
	if err := schema.Validate(document); err != nil {
		return Document{}, schemaError(err)
	}

	data, err := json.Marshal(document)
	if err != nil {
		return Document{}, err
	}
	var manifest declarations
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Document{}, err
	}
	if err := manifest.validate(); err != nil {
		return Document{}, err
	}
	return Document{Result{ID: manifest.ID, Version: manifest.Version, Status: manifest.Status}, data}, nil
}

func schemaError(err error) error {
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		return err
	}
	var messages []string
	collectErrors(validation, &messages)
	slices.Sort(messages)
	return fmt.Errorf("schema validation failed:\n  %s", strings.Join(slices.Compact(messages), "\n  "))
}

var pointerEscape = strings.NewReplacer("~", "~0", "/", "~1")

func collectErrors(issue *jsonschema.ValidationError, messages *[]string) {
	if len(issue.Causes) > 0 {
		for _, cause := range issue.Causes {
			collectErrors(cause, messages)
		}
		return
	}

	var message string
	switch problem := issue.ErrorKind.(type) {
	case *kind.AdditionalProperties:
		properties := slices.Clone(problem.Properties)
		slices.Sort(properties)
		message = fmt.Sprintf("unknown properties %q", properties)
	case *kind.Pattern:
		message = patternMessage(issue.SchemaURL, problem.Want)
	default:
		message = issue.BasicOutput().Error.String()
	}

	var pointer strings.Builder
	for _, segment := range issue.InstanceLocation {
		pointer.WriteByte('/')
		pointer.WriteString(pointerEscape.Replace(segment))
	}
	// Keep input-controlled locations and diagnostics on one line.
	*messages = append(*messages, fmt.Sprintf("%q: %s", pointer.String(), singleLine(message)))
}

func patternMessage(location, pattern string) string {
	switch {
	case strings.HasSuffix(location, "/bundlePath"):
		return "expected a safe relative path with no dot segments"
	case strings.HasSuffix(location, "/httpPath"):
		return "expected a canonical absolute URL path"
	case strings.HasSuffix(location, "/moduleId"):
		return "expected a lowercase namespaced module ID such as ploos.awareness"
	case strings.HasSuffix(location, "/version"):
		return "expected a semantic version such as 1.2.3"
	case strings.HasSuffix(location, "/image/properties/reference"):
		return "expected a registry-qualified image pinned by SHA-256 digest"
	default:
		return fmt.Sprintf("value must match pattern %s", pattern)
	}
}

func singleLine(s string) string {
	quoted, _ := json.Marshal(s)
	return string(quoted[1 : len(quoted)-1])
}
