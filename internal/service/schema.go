package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
)

// schema is the part of JSON Schema that tools.json uses.
type schema struct {
	Type       string             `json:"type"`
	Enum       []string           `json:"enum"`
	Properties map[string]*schema `json:"properties"`
	Required   []string           `json:"required"`
	Items      *schema            `json:"items"`
	Minimum    *float64           `json:"minimum"`
	Maximum    *float64           `json:"maximum"`
}

// inputs holds each tool's input schema by tool name.
var inputs = func() map[string]*schema {
	var tools []struct {
		Name        string
		InputSchema *schema
	}
	if err := json.Unmarshal(firefox.Tools, &tools); err != nil {
		panic(err)
	}
	schemas := map[string]*schema{}
	for _, tool := range tools {
		schemas[tool.Name] = tool.InputSchema
	}
	return schemas
}()

func checkArguments(tool string, arguments json.RawMessage) error {
	var value any
	if err := json.Unmarshal(arguments, &value); err != nil {
		return err
	}
	return inputs[tool].check("the arguments", value)
}

// check explains what is wrong with a value, without repeating the value.
func (s *schema) check(name string, value any) error {
	valid := false
	switch v := value.(type) {
	case map[string]any:
		if s.Type != "object" {
			break
		}
		return s.checkObject(v)
	case []any:
		if s.Type != "array" {
			break
		}
		for _, item := range v {
			if err := s.Items.check("each item of "+name, item); err != nil {
				return err
			}
		}
		return nil
	case string:
		valid = s.Type == "string"
		if valid && s.Enum != nil && !slices.Contains(s.Enum, v) {
			return fmt.Errorf("%s must be one of: %s", name, strings.Join(s.Enum, ", "))
		}
	case bool:
		valid = s.Type == "boolean"
	case float64:
		valid = s.Type == "number" || s.Type == "integer" && v == float64(int64(v))
		if valid && (s.Minimum != nil && v < *s.Minimum || s.Maximum != nil && v > *s.Maximum) {
			return fmt.Errorf("%s is out of range", name)
		}
	}
	if !valid {
		return fmt.Errorf("%s must be of type %s", name, s.Type)
	}
	return nil
}

func (s *schema) checkObject(object map[string]any) error {
	for _, name := range s.Required {
		if _, ok := object[name]; !ok {
			return fmt.Errorf("%s is missing", name)
		}
	}
	for name, value := range object {
		property := s.Properties[name]
		if property == nil {
			return fmt.Errorf("there is no argument called %q", name)
		}
		if err := property.check(name, value); err != nil {
			return err
		}
	}
	return nil
}
