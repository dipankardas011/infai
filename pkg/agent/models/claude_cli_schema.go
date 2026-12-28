package models

import (
	"slices"
	"strconv"
	"strings"
)

// Claude Code compiles the output schema strictly and, when it cannot, drops it
// without an error: StructuredOutput is never offered and the turn ends as a
// success with no structured_output. Every tool shares that one schema, so a
// single unusual MCP schema breaks every turn. Tool schemas are therefore
// reduced to the keywords below before they are embedded. Dropping a keyword
// only loosens what the model may send; the tool still checks its arguments.
var claudeSchemaKeywords = map[string]bool{
	"type": true, "enum": true, "const": true, "default": true, "nullable": true,
	"title": true, "description": true, "examples": true, "format": true,
	"properties": true, "patternProperties": true, "additionalProperties": true,
	"required": true, "propertyNames": true, "minProperties": true, "maxProperties": true,
	"items": true, "additionalItems": true, "contains": true, "uniqueItems": true,
	"minItems": true, "maxItems": true, "minLength": true, "maxLength": true,
	"minimum": true, "maximum": true, "exclusiveMinimum": true, "exclusiveMaximum": true,
	"multipleOf": true, "allOf": true, "anyOf": true, "oneOf": true, "not": true,
	"if": true, "then": true, "else": true,
}

// claudePortableSchema rewrites one tool schema into that subset. Local $ref
// pointers are inlined because they are relative to the tool's own root, which
// stops being the root once the schema is embedded. seen holds the references
// being expanded, so a recursive type ends in an open schema.
func claudePortableSchema(node, root any, seen []string) any {
	schema, ok := node.(map[string]any)
	if !ok {
		return node
	}
	out := map[string]any{}
	if ref, ok := schema["$ref"].(string); ok && !slices.Contains(seen, ref) {
		if target, ok := claudeSchemaPointer(root, ref); ok {
			if resolved, ok := claudePortableSchema(target, root, append(slices.Clone(seen), ref)).(map[string]any); ok {
				out = resolved
			}
		}
	}
	for key, value := range schema {
		if !claudeSchemaKeywords[key] {
			continue
		}
		switch key {
		case "properties", "patternProperties":
			// The keys here are property names, not keywords.
			if named, ok := value.(map[string]any); ok {
				cleaned := make(map[string]any, len(named))
				for name, child := range named {
					cleaned[name] = claudePortableSchema(child, root, seen)
				}
				value = cleaned
			}
		case "allOf", "anyOf", "oneOf", "items":
			if list, ok := value.([]any); ok {
				cleaned := make([]any, len(list))
				for i, child := range list {
					cleaned[i] = claudePortableSchema(child, root, seen)
				}
				value = cleaned
			} else {
				value = claudePortableSchema(value, root, seen)
			}
		case "additionalProperties", "additionalItems", "contains", "propertyNames", "not", "if", "then", "else":
			value = claudePortableSchema(value, root, seen)
		}
		out[key] = value
	}
	return out
}

// claudeSchemaPointer follows a "#/a/b" JSON pointer within root.
func claudeSchemaPointer(root any, ref string) (any, bool) {
	path, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil, false
	}
	node := root
	for _, token := range strings.Split(path, "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		switch current := node.(type) {
		case map[string]any:
			node, ok = current[token]
		case []any:
			index, err := strconv.Atoi(token)
			if ok = err == nil && index >= 0 && index < len(current); ok {
				node = current[index]
			}
		default:
			ok = false
		}
		if !ok {
			return nil, false
		}
	}
	return node, true
}
