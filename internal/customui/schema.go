package customui

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	maxSchemaBytes    = 1 << 20
	maxElements       = 200
	maxNestingDepth   = 5
	maxStringValueLen = 20000
)

var allowedElementTypes = map[string]bool{
	"heading":    true,
	"text":       true,
	"markdown":   true,
	"metric":     true,
	"status":     true,
	"table":      true,
	"list":       true,
	"tag":        true,
	"button":     true,
	"input":      true,
	"select":     true,
	"switch":     true,
	"progress":   true,
	"link":       true,
	"line_chart": true,
	"bar_chart":  true,
	"pie_chart":  true,
	"chart":      true,
	"audio":      true,
	"video":      true,
	// html renders a self-contained HTML fragment in a sandboxed iframe
	// (allow-scripts, opaque origin) on the client; the backend only stores it.
	"html": true,
	// embed points at an allow-listed live URL (dashboards such as Grafana)
	// rendered in a sandboxed iframe on the client.
	"embed":   true,
	"group":   true,
	"columns": true,
}

// ValidateSchema 只接受受控的界面 JSON，不执行其中的 HTML、脚本或表达式。
func ValidateSchema(raw string) error {
	if strings.TrimSpace(raw) == "" || len(raw) > maxSchemaBytes {
		return ErrInvalidSchema
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSchema, err)
	}
	var version int
	if err := json.Unmarshal(root["version"], &version); err != nil || version != 1 {
		return fmt.Errorf("%w: version must be 1", ErrInvalidSchema)
	}
	var elements []json.RawMessage
	if err := json.Unmarshal(root["elements"], &elements); err != nil || len(elements) > maxElements {
		return fmt.Errorf("%w: elements must be an array with at most %d items", ErrInvalidSchema, maxElements)
	}
	if elements == nil {
		return fmt.Errorf("%w: elements is required", ErrInvalidSchema)
	}
	for _, element := range elements {
		if err := validateElement(element, 0); err != nil {
			return err
		}
	}
	return nil
}

func validateElement(raw json.RawMessage, depth int) error {
	if depth > maxNestingDepth {
		return fmt.Errorf("%w: nesting is too deep", ErrInvalidSchema)
	}
	var element map[string]json.RawMessage
	if err := json.Unmarshal(raw, &element); err != nil {
		return fmt.Errorf("%w: element must be an object", ErrInvalidSchema)
	}
	var typ string
	if err := json.Unmarshal(element["type"], &typ); err != nil || !allowedElementTypes[typ] {
		return fmt.Errorf("%w: unsupported element type", ErrInvalidSchema)
	}
	if typ == "html" {
		if err := validateHTMLElement(element); err != nil {
			return err
		}
	}
	if typ == "embed" {
		if err := validateEmbedElement(element); err != nil {
			return err
		}
	}
	var props map[string]json.RawMessage
	if value := element["props"]; len(value) > 0 {
		if err := json.Unmarshal(value, &props); err != nil {
			return fmt.Errorf("%w: props must be an object", ErrInvalidSchema)
		}
		if err := validateValues(props); err != nil {
			return err
		}
	}
	for _, key := range []string{"children", "elements"} {
		if value := element[key]; len(value) > 0 {
			var children []json.RawMessage
			if err := json.Unmarshal(value, &children); err != nil || len(children) > maxElements {
				return fmt.Errorf("%w: nested elements must be an array", ErrInvalidSchema)
			}
			for _, child := range children {
				if err := validateElement(child, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateValues(values map[string]json.RawMessage) error {
	for _, raw := range values {
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("%w: invalid property", ErrInvalidSchema)
		}
		if err := validateValue(value); err != nil {
			return err
		}
	}
	return nil
}

func validateValue(value any) error {
	switch item := value.(type) {
	case string:
		if len(item) > maxStringValueLen || strings.Contains(strings.ToLower(item), "<script") {
			return fmt.Errorf("%w: unsafe text property", ErrInvalidSchema)
		}
	case []any:
		for _, child := range item {
			if err := validateValue(child); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, child := range item {
			if err := validateValue(child); err != nil {
				return err
			}
		}
	}
	return nil
}

const maxHTMLContentBytes = 256 * 1024

// validateHTMLElement constrains the html element to a self-contained
// document: a content/html prop up to 256KB and no references to outside
// resources (network, storage, parent document). The client renders it inside
// a sandboxed iframe, so the store-side rules exist to keep archives portable
// and to block exfiltration attempts from the fragment itself.
func validateHTMLElement(element map[string]json.RawMessage) error {
	sources := [][]byte{element["props"]}
	if raw := element["props"]; len(raw) > 0 {
		var props map[string]json.RawMessage
		if err := json.Unmarshal(raw, &props); err != nil {
			return fmt.Errorf("%w: props must be an object", ErrInvalidSchema)
		}
		for _, key := range []string{"content", "html"} {
			sources = append(sources, props[key])
		}
	}
	content := ""
	found := false
	for _, source := range sources {
		if len(source) == 0 {
			continue
		}
		var value string
		if err := json.Unmarshal(source, &value); err != nil || value == "" {
			continue
		}
		if found {
			return fmt.Errorf("%w: html element accepts a single content property", ErrInvalidSchema)
		}
		content, found = value, true
	}
	if !found {
		return fmt.Errorf("%w: html element requires props.content", ErrInvalidSchema)
	}
	if len(content) > maxHTMLContentBytes {
		return fmt.Errorf("%w: html content exceeds %d bytes", ErrInvalidSchema, maxHTMLContentBytes)
	}
	lower := strings.ToLower(content)
	for _, marker := range []string{
		"<script src", "<iframe", "<object", "<embed", "<link", "srcdoc",
		"fetch(", "xmlhttprequest", "import(", "navigator.", "localStorage",
		"sessionstorage", "indexeddb", "postmessage", "document.cookie",
	} {
		if strings.Contains(lower, marker) {
			return fmt.Errorf("%w: html content must be self-contained (no external loads, storage, or parent access): %q", ErrInvalidSchema, marker)
		}
	}
	return nil
}

// validateEmbedElement constrains the embed element to a single http(s) URL.
// Host allow-listing happens in the service layer (config-provided), so this
// only checks structure: a non-empty absolute http(s) URL, no javascript/data
// schemes, and a bounded length.
func validateEmbedElement(element map[string]json.RawMessage) error {
	var props map[string]json.RawMessage
	if raw := element["props"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &props); err != nil {
			return fmt.Errorf("%w: props must be an object", ErrInvalidSchema)
		}
	}
	raw := props["url"]
	if len(raw) == 0 {
		return fmt.Errorf("%w: embed element requires props.url", ErrInvalidSchema)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || value == "" {
		return fmt.Errorf("%w: embed url must be a non-empty string", ErrInvalidSchema)
	}
	if len(value) > 2048 {
		return fmt.Errorf("%w: embed url is too long", ErrInvalidSchema)
	}
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return fmt.Errorf("%w: embed url must be an absolute http(s) URL", ErrInvalidSchema)
	}
	return nil
}

// EmbedAllowedHost reports whether an embed URL's host is on the allow-list.
// An empty allow-list rejects every embed.
func EmbedAllowedHost(rawURL string, allowedHosts []string) bool {
	if len(allowedHosts) == 0 {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	rest := strings.TrimPrefix(strings.TrimPrefix(lower, "https://"), "http://")
	// authority = host[:port]; cut path/query/fragment first, then port.
	for _, cut := range []string{"/", "?", "#"} {
		if idx := strings.Index(rest, cut); idx >= 0 {
			rest = rest[:idx]
		}
	}
	host := rest
	if at := strings.IndexByte(rest, '@'); at >= 0 {
		host = rest[at+1:]
	}
	// host now is "grafana.internal:3000" or bare "grafana.internal".
	for _, allowed := range allowedHosts {
		if strings.EqualFold(host, strings.TrimSpace(allowed)) {
			return true
		}
	}
	return false
}
