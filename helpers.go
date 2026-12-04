package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	srvConfig "github.com/CHESSComputing/golib/config"
	"github.com/gin-gonic/gin"
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Field describes one value the user must dictate.
// Nested objects are flattened: {"address":{"city":""}} -> Path ["address","city"].
type Field struct {
	Path     []string `json:"path"`
	Type     string   `json:"type"`               // int | float | string | bool | list
	ElemType string   `json:"elemType,omitempty"` // for lists: int | float | string | bool
}

// ---------- template parsing (order-preserving) ----------

func parseTemplate(raw []byte) ([]Field, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // distinguish 1 from 1.0
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("template must be a JSON object")
	}
	var fields []Field
	if err := readObject(dec, nil, &fields); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if len(fields) == 0 {
		return nil, errors.New("template has no fields")
	}
	return fields, nil
}

// readObject expects the opening '{' to be consumed already.
func readObject(dec *json.Decoder, prefix []string, out *[]Field) error {
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		key, ok := keyTok.(string)
		if !ok {
			return errors.New("expected object key")
		}
		path := append(append([]string{}, prefix...), key)
		if err := readValue(dec, path, out); err != nil {
			return err
		}
	}
	_, err := dec.Token() // closing '}'
	return err
}

func readValue(dec *json.Decoder, path []string, out *[]Field) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch v := tok.(type) {
	case json.Delim:
		if v == '{' {
			return readObject(dec, path, out)
		}
		// '[' : infer element type from all items
		elem := ""
		for dec.More() {
			var item interface{}
			if err := dec.Decode(&item); err != nil {
				return err
			}
			elem = mergeType(elem, scalarType(item))
		}
		if _, err := dec.Token(); err != nil { // closing ']'
			return err
		}
		if elem == "" {
			elem = "string"
		}
		*out = append(*out, Field{Path: path, Type: "list", ElemType: elem})
	case json.Number:
		t := "int"
		if strings.ContainsAny(v.String(), ".eE") {
			t = "float"
		}
		*out = append(*out, Field{Path: path, Type: t})
	case bool:
		*out = append(*out, Field{Path: path, Type: "bool"})
	default: // string, null
		*out = append(*out, Field{Path: path, Type: "string"})
	}
	return nil
}

func scalarType(v interface{}) string {
	switch x := v.(type) {
	case json.Number:
		if strings.ContainsAny(x.String(), ".eE") {
			return "float"
		}
		return "int"
	case bool:
		return "bool"
	default:
		return "string"
	}
}

func mergeType(a, b string) string {
	switch {
	case a == "":
		return b
	case a == b:
		return a
	case (a == "int" && b == "float") || (a == "float" && b == "int"):
		return "float"
	default:
		return "string"
	}
}

// ---------- template loading ----------

// loadTemplate accepts either inline JSON ("{...}") or the name of a
// file in templatesDir (with or without ".json").
func loadTemplate(param string) (raw []byte, source string, err error) {
	p := strings.TrimSpace(param)
	if p == "" {
		return nil, "", errors.New("missing ?template= parameter")
	}
	if strings.HasPrefix(p, "{") {
		return []byte(p), "inline template", nil
	}
	name := strings.TrimSuffix(p, ".json")
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return nil, "", errors.New("invalid template name")
	}
	tmplDir := srvConfig.Config.VoiceTemplateService.TemplatesDir
	raw, err = os.ReadFile(filepath.Join(tmplDir, name+".json"))
	if err != nil {
		return nil, "", fmt.Errorf("template %q not found", name)
	}
	return raw, name, nil
}

// resolveTimeout returns the per-prompt response timeout in seconds.
// 0 means "wait indefinitely". Priority: ?timeout= query, then the
// ResolveTimeout configuration parameter, then 0. Values are clamped to 0..3600.
func resolveTimeout(c *gin.Context) int {
	parse := func(v string) (int, bool) {
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 0 {
			return 0, false
		}
		return min(n, 3600), true
	}
	if n, ok := parse(c.Query("timeout")); ok {
		return n
	}
	respTimeout := srvConfig.Config.VoiceTemplateService.ResponseTimeout
	return respTimeout
}

func listTemplates() []string {
	tmplDir := srvConfig.Config.VoiceTemplateService.TemplatesDir
	entries, _ := os.ReadDir(tmplDir)
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(names)
	return names
}
