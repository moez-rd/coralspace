package tool

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type ParameterType string

const (
	Text    ParameterType = "string"
	Integer ParameterType = "integer"
	Boolean ParameterType = "boolean"
	// Of texts.
	List ParameterType = "array"
)

type Parameter struct {
	Name        string
	Type        ParameterType
	Description string
	// The values that a text may take. Nil for any.
	Enum     []string
	Required bool
	// Nil if there is none.
	Default any
}

type RefusedError struct {
	// The parameter, memory or timeLimit.
	Field  string
	Reason string
}

func (e *RefusedError) Error() string { return e.Reason }

// JSON in a browser rounds integers that are longer.
const maxInteger = 1e15 - 1

// Never a number: browsers would move it to the front of its object, and a form keeps the order of the file.
var validParameter = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Parameters as a tool declares them: in a part of JSON Schema, and in the order of the file.
func parseParameters(node *yaml.Node) ([]Parameter, error) {
	if node.IsZero() {
		return nil, nil
	}
	schema, err := read(node, "type", "properties", "required")
	if err != nil {
		return nil, err
	}
	if schema.text("type") != "object" {
		return nil, errors.New("its type is object")
	}
	var required []string
	if err := schema.decode("required", &required); err != nil {
		return nil, err
	}
	properties := mapping{}
	if node := schema.values["properties"]; node != nil {
		if properties, err = read(node); err != nil {
			return nil, fmt.Errorf("properties: %w", err)
		}
	}
	parameters := make([]Parameter, len(properties.keys))
	for i, name := range properties.keys {
		if !validParameter.MatchString(name) {
			return nil, fmt.Errorf("%q: a name has 1 to 64 lowercase letters, digits and _, and starts with a letter", name)
		}
		if parameters[i], err = parseParameter(name, properties.values[name]); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		parameters[i].Required = slices.Contains(required, name)
	}
	for _, name := range required {
		if properties.values[name] == nil {
			return nil, fmt.Errorf("required names %q, which is not among the properties", name)
		}
	}
	return parameters, nil
}

func parseParameter(name string, node *yaml.Node) (Parameter, error) {
	schema, err := read(node, "type", "description", "enum", "items", "default")
	if err != nil {
		return Parameter{}, err
	}
	parameter := Parameter{Name: name, Type: ParameterType(schema.text("type"))}
	if err := schema.decode("description", &parameter.Description); err != nil {
		return Parameter{}, err
	}
	switch parameter.Type {
	case Text, Integer, Boolean:
		if schema.values["items"] != nil {
			return Parameter{}, errors.New("only an array has items")
		}
	case List:
		if schema.values["items"] == nil {
			return Parameter{}, errors.New("an array needs items, of type string")
		}
		items, err := read(schema.values["items"], "type")
		if err != nil {
			return Parameter{}, fmt.Errorf("items: %w", err)
		}
		if items.text("type") != string(Text) {
			return Parameter{}, errors.New("the items of an array are of type string")
		}
	default:
		return Parameter{}, fmt.Errorf("its type is %q: take string, integer, boolean or array", parameter.Type)
	}
	if schema.values["enum"] != nil {
		if err := schema.decode("enum", &parameter.Enum); err != nil {
			return Parameter{}, err
		}
		switch sorted := slices.Sorted(slices.Values(parameter.Enum)); {
		case parameter.Type != Text:
			return Parameter{}, errors.New("only a string has an enum")
		case len(sorted) == 0 || sorted[0] == "":
			return Parameter{}, errors.New("an enum lists one value or more, none of them empty")
		case len(slices.Compact(sorted)) < len(parameter.Enum):
			return Parameter{}, errors.New("an enum lists each value once")
		}
	}
	if schema.values["default"] != nil {
		var value any
		if err := schema.decode("default", &value); err != nil {
			return Parameter{}, err
		}
		if parameter.Default, err = parameter.check(value); err != nil {
			return Parameter{}, fmt.Errorf("default: %w", err)
		}
	}
	return parameter, nil
}

type mapping struct {
	keys   []string
	values map[string]*yaml.Node
}

// Refuses every other key than these, if any are given.
func read(node *yaml.Node, known ...string) (mapping, error) {
	if node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node.Kind != yaml.MappingNode {
		return mapping{}, errors.New("it is no mapping")
	}
	found := mapping{values: map[string]*yaml.Node{}}
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i].Value
		if len(known) > 0 && !slices.Contains(known, key) {
			return mapping{}, fmt.Errorf("%q is outside the part of JSON Schema that tools use; take %s", key, strings.Join(known, ", "))
		}
		if found.values[key] != nil {
			return mapping{}, fmt.Errorf("%q is there twice", key)
		}
		found.keys = append(found.keys, key)
		found.values[key] = node.Content[i+1]
	}
	return found, nil
}

func (m mapping) text(key string) string {
	if m.values[key] == nil {
		return ""
	}
	return m.values[key].Value
}

func (m mapping) decode(key string, into any) error {
	if m.values[key] == nil {
		return nil
	}
	if err := m.values[key].Decode(into); err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	return nil
}

// The values that a run gets, with the defaults of those left out.
func (t Tool) Complete(given map[string]any) (map[string]any, error) {
	completed := map[string]any{}
	for _, parameter := range t.Parameters {
		value, ok := given[parameter.Name]
		if !ok && parameter.Default != nil {
			value, ok = parameter.Default, true
		}
		if ok {
			var err error
			if value, err = parameter.check(value); err != nil {
				return nil, &RefusedError{parameter.Name, err.Error()}
			}
			completed[parameter.Name] = value
		}
		if parameter.Required && (!ok || isEmpty(value)) {
			return nil, &RefusedError{parameter.Name, t.Name + " needs a value here"}
		}
	}
	for name := range given {
		if !slices.ContainsFunc(t.Parameters, func(parameter Parameter) bool { return parameter.Name == name }) {
			return nil, &RefusedError{name, fmt.Sprintf("%s has no parameter %q", t.Name, name)}
		}
	}
	return completed, nil
}

func isEmpty(value any) bool {
	switch value := value.(type) {
	case string:
		return value == ""
	case []string:
		return len(value) == 0
	}
	return false
}

// Takes a value as JSON or YAML reads it.
func (p Parameter) check(value any) (any, error) {
	switch p.Type {
	case Integer:
		return checkInteger(value)
	case Boolean:
		if _, ok := value.(bool); !ok {
			return nil, errors.New("it takes true or false")
		}
		return value, nil
	case List:
		return checkList(value)
	}
	text, ok := value.(string)
	if !ok {
		return nil, errors.New("it takes a text")
	}
	if p.Enum != nil && !slices.Contains(p.Enum, text) {
		return nil, fmt.Errorf("it takes one of %s", strings.Join(p.Enum, ", "))
	}
	return text, checkText(text)
}

func checkInteger(value any) (any, error) {
	var number int64
	switch value := value.(type) {
	case int:
		number = int64(value)
	case int64:
		number = value
	case float64:
		if value != math.Trunc(value) || math.Abs(value) > maxInteger {
			return nil, errNoInteger
		}
		number = int64(value)
	default:
		return nil, errNoInteger
	}
	if number > maxInteger || number < -maxInteger {
		return nil, errNoInteger
	}
	return number, nil
}

var errNoInteger = errors.New("it takes a whole number of at most 15 digits")

func checkList(value any) (any, error) {
	if texts, ok := value.([]string); ok {
		return texts, nil
	}
	values, ok := value.([]any)
	if !ok {
		return nil, errors.New("it takes a list of texts")
	}
	texts := make([]string, len(values))
	for i, one := range values {
		if texts[i], ok = one.(string); !ok || texts[i] == "" {
			return nil, errors.New("it takes a list of texts, none of them empty")
		}
		if err := checkText(texts[i]); err != nil {
			return nil, err
		}
	}
	return texts, nil
}

// PostgreSQL keeps no such character, and no program takes it in an argument.
func checkText(text string) error {
	if strings.Contains(text, "\x00") {
		return errors.New("a text holds no character U+0000")
	}
	return nil
}
