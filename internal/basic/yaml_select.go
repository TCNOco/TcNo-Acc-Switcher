package basic

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tidwall/gjson"
	"go.yaml.in/yaml/v3"
)

// YAML_SELECT::<file or glob>::<gjson path>[|transform(...)]
//
// The file is parsed as YAML, converted to JSON and queried with gjson. A glob
// picks the most recently modified match, so a launcher that renamed its
// settings file (Riot: RiotClientPrivateSettings.yaml -> RiotGamesPrivateSettings.yaml)
// resolves to whichever file it currently writes.
const yamlSelectPrefix = "YAML_SELECT"

func isYAMLSelect(v string) bool {
	return strings.HasPrefix(strings.TrimSpace(v), yamlSelectPrefix+"::")
}

type yamlSelectQuery struct {
	filePath   string
	jsonPath   string
	transforms string
}

func parseYAMLSelect(raw string) (yamlSelectQuery, error) {
	raw = strings.TrimSpace(raw)
	if !isYAMLSelect(raw) {
		return yamlSelectQuery{}, fmt.Errorf("not a YAML_SELECT reference")
	}
	ps := splitTransformPipeline(raw)
	base := ps.base
	transforms := ""
	if ps.hasTransforms {
		transforms = strings.TrimSpace(raw[len(base):])
	}
	fp, jp, ok := parseJSONPathAction(yamlSelectPrefix, base)
	fp, jp = strings.TrimSpace(fp), strings.TrimSpace(jp)
	if !ok || fp == "" || jp == "" {
		return yamlSelectQuery{}, fmt.Errorf("invalid YAML_SELECT reference")
	}
	return yamlSelectQuery{filePath: fp, jsonPath: jp, transforms: transforms}, nil
}

// resolveYAMLSelectFile expands a glob to its newest regular-file match.
func resolveYAMLSelectFile(pattern string) (string, error) {
	if !hasGlobPattern(pattern) {
		return pattern, nil
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return "", fmt.Errorf("glob %q: %w", pattern, err)
	}
	newest := ""
	var newestMod int64
	for _, m := range matches {
		st, err := os.Stat(m)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		if mt := st.ModTime().UnixNano(); newest == "" || mt > newestMod {
			newest, newestMod = m, mt
		}
	}
	if newest == "" {
		return "", fmt.Errorf("no file matches %q", pattern)
	}
	return newest, nil
}

func readYAMLAsJSON(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open YAML file: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxDescriptorJSONFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("read YAML file: %w", err)
	}
	defer clear(data)
	if len(data) > maxDescriptorJSONFileSize {
		return nil, fmt.Errorf("YAML file exceeds the size limit")
	}
	var doc any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse YAML file: %w", err)
	}
	out, err := json.Marshal(yamlToJSONCompatible(doc))
	if err != nil {
		return nil, fmt.Errorf("convert YAML to JSON: %w", err)
	}
	return out, nil
}

// yamlToJSONCompatible turns map[any]any nodes (non-string YAML keys) into
// map[string]any so encoding/json accepts the document.
func yamlToJSONCompatible(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			x[k] = yamlToJSONCompatible(child)
		}
		return x
	case map[any]any:
		m := make(map[string]any, len(x))
		for k, child := range x {
			m[fmt.Sprint(k)] = yamlToJSONCompatible(child)
		}
		return m
	case []any:
		for i, child := range x {
			x[i] = yamlToJSONCompatible(child)
		}
		return x
	default:
		return x
	}
}

// selectYAMLValue reads filePath (already expanded) and returns the string at
// jsonPath, with any transform pipeline applied.
func selectYAMLValue(q yamlSelectQuery, filePath string) (string, error) {
	path, err := resolveYAMLSelectFile(filePath)
	if err != nil {
		return "", err
	}
	data, err := readYAMLAsJSON(path)
	if err != nil {
		return "", err
	}
	defer clear(data)
	res := gjson.GetBytes(data, q.jsonPath)
	if !res.Exists() || res.Type == gjson.Null {
		return "", fmt.Errorf("YAML value is missing")
	}
	value := strings.TrimSpace(res.String())
	if value == "" {
		return "", fmt.Errorf("YAML value is empty")
	}
	return strings.TrimSpace(applyVariableTransformPipeline(value + q.transforms)), nil
}
