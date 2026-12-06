package convert

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadReplaceFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "r.json")
	os.WriteFile(p, []byte(`{"mcconv":"replace","version":1,"target":"bedrock","rows":[
		{"from":"barrier","to":"invisible_bedrock"},{"from":"","to":""},
		{"from":"stone","to":"addon:custom_block[stage=1,lit=true]"}]}`), 0o644)
	spec, err := ReadReplaceFile(p, "bedrock")
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseReplace(spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 || m["minecraft:barrier"] != "minecraft:invisible_bedrock" || !strings.HasPrefix(m["minecraft:stone"], "addon:custom_block[") {
		t.Errorf("got %v", m)
	}
	if _, err := ReadReplaceFile(p, "java"); err == nil || !strings.Contains(err.Error(), "to Bedrock, not to Java") {
		t.Errorf("wrong direction: %v", err)
	}
	os.WriteFile(p, []byte(`{"rows":[]}`), 0o644)
	if _, err := ReadReplaceFile(p, "bedrock"); err == nil {
		t.Error("a file without the mcconv mark was read")
	}
}
