package service

import (
	"encoding/json"
	"testing"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
)

func TestArguments(t *testing.T) {
	number := func(n float64) *float64 { return &n }
	tool := &schema{Type: "object", Required: []string{"tab"}, Properties: map[string]*schema{
		"tab":    {Type: "string"},
		"action": {Type: "string", Enum: []string{"back", "forward"}},
		"count":  {Type: "integer", Minimum: number(1), Maximum: number(5)},
		"names":  {Type: "array", Items: &schema{Type: "string"}},
		"whole":  {Type: "boolean"},
	}}
	for arguments, want := range map[string]string{
		`{"tab":"t1"}`: "",
		`{"tab":"t1","action":"back","count":5,"names":["a"],"whole":true}`: "",
		`{}`:                          "tab is missing",
		`[]`:                          "the arguments must be of type object",
		`{"tab":1}`:                   "tab must be of type string",
		`{"tab":null}`:                "tab must be of type string",
		`{"tab":"t1","action":"up"}`:  "action must be one of: back, forward",
		`{"tab":"t1","count":1.5}`:    "count must be of type integer",
		`{"tab":"t1","count":6}`:      "count is out of range",
		`{"tab":"t1","names":[1]}`:    "each item of names must be of type string",
		`{"tab":"t1","whole":"true"}`: "whole must be of type boolean",
		`{"tab":"t1","adress":"x"}`:   `there is no argument called "adress"`,
	} {
		var value any
		json.Unmarshal([]byte(arguments), &value)
		got := ""
		if err := tool.check("the arguments", value); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", arguments, got, want)
		}
	}
}

// A keyword that the validator doesn't know would be ignored silently.
func TestToolSchemasUseKnownKeywords(t *testing.T) {
	var tools []struct {
		Name        string
		InputSchema map[string]any
	}
	json.Unmarshal(firefox.Tools, &tools)
	allowed := map[string]bool{
		"type": true, "description": true, "enum": true, "items": true, "minimum": true, "maximum": true,
		"properties": true, "required": true, "additionalProperties": true,
	}
	var walk func(name string, schema map[string]any)
	walk = func(name string, schema map[string]any) {
		for keyword := range schema {
			if !allowed[keyword] {
				t.Errorf("%s uses %s, which is not checked", name, keyword)
			}
		}
		if schema["type"] == "object" && schema["additionalProperties"] != false {
			t.Errorf("%s must refuse unknown arguments", name)
		}
		properties, _ := schema["properties"].(map[string]any)
		for property, inner := range properties {
			walk(name+"."+property, inner.(map[string]any))
		}
		if items, ok := schema["items"].(map[string]any); ok {
			walk(name+" items", items)
		}
	}
	for _, tool := range tools {
		walk(tool.Name, tool.InputSchema)
	}
}
