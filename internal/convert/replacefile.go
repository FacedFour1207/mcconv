package convert

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// ReplaceFile is a saved set of block replacements: the GUI writes and reads
// it, and the command line takes it as -replace @file.json.
type ReplaceFile struct {
	Mcconv  string       `json:"mcconv"` // always "replace"
	Version int          `json:"version"`
	Target  string       `json:"target"` // edition written: "bedrock" | "java"
	Name    string       `json:"name,omitempty"`
	Rows    []ReplaceRow `json:"rows"`
}

// ReplaceRow is one replacement: a source edition id and a target id.
type ReplaceRow struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ReadReplaceFile reads a ReplaceFile for a conversion that writes target
// and returns it as a -replace value ("from=to,...").
func ReadReplaceFile(path, target string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var f ReplaceFile
	if err := json.Unmarshal(b, &f); err != nil || f.Mcconv != "replace" {
		return "", fmt.Errorf("%s is not a block replacement file saved by mcconv", path)
	}
	if f.Target != target {
		return "", fmt.Errorf("%s replaces blocks for conversions to %s, not to %s", path, edName(f.Target), edName(target))
	}
	var parts []string
	for _, r := range f.Rows {
		if strings.TrimSpace(r.From) == "" && strings.TrimSpace(r.To) == "" {
			continue
		}
		parts = append(parts, strings.TrimSpace(r.From)+"="+strings.TrimSpace(r.To))
	}
	return strings.Join(parts, ","), nil
}

func edName(e string) string {
	switch e {
	case "bedrock":
		return "Bedrock"
	case "java":
		return "Java"
	}
	return fmt.Sprintf("%q", e)
}
