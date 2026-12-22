package yamledit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The editor checks keys of a configuration while they are typed, see TestEditorRules in
// internal/server/editing.
func TestEditorConfigKey(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Names struct {
			ConfigKey string `json:"configKey"`
		} `json:"names"`
	}
	if err := json.Unmarshal(data, &rules); err != nil {
		t.Fatal(err)
	}
	if rules.Names.ConfigKey != configKeyPattern.String() {
		t.Errorf("names.configKey %s, the server has %s", rules.Names.ConfigKey, configKeyPattern)
	}
}
