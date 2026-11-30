/*
 Copyright (C) 2026 fkzys <fkzys@proton.me>
                    https://github.com/fkzys/dotm

 SPDX-License-Identifier: AGPL-3.0-or-later

 You should have received a copy of the GNU Affero General Public License
 along with this program.  If not, see <https://www.gnu.org/licenses/>.
*/

package tmpl

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

// FuncMap returns the custom template functions available in all templates.
func FuncMap() template.FuncMap {
	return template.FuncMap{
		"output":   fnOutput,
		"fromYaml": fnFromYaml,
		"joinPath": filepath.Join,
		"hasKey":   fnHasKey,
		"replace":  fnReplace,
		"default":  fnDefault,
	}
}

// output runs a command and returns its stdout, trimmed of trailing newlines.
//
// Usage in templates:
//
//	{{ output "sops" "-d" "secrets.enc.yaml" }}
//	{{ $s := output "sops" "-d" (joinPath .sourceDir "secrets.enc.yaml") | fromYaml }}
func fnOutput(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s",
			name, strings.Join(args, " "), err, stderr.String())
	}

	return strings.TrimRight(stdout.String(), "\n"), nil
}

// fromYaml parses a YAML string into a map.
//
// Usage in templates:
//
//	{{ $s := output "sops" "-d" "file.yaml" | fromYaml }}
//	{{ index $s "key" }}
func fnFromYaml(s string) (map[string]any, error) {
	var result map[string]any
	if err := yaml.Unmarshal([]byte(s), &result); err != nil {
		return nil, fmt.Errorf("fromYaml: %w", err)
	}
	return result, nil
}

// hasKey checks whether a map contains a given key.
//
// Usage in templates:
//
//	{{ if hasKey $map "key" }}...{{ end }}
func fnHasKey(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

// replace replaces all occurrences of old with new in s.
// Argument order matches chezmoi: old, new, s.
//
// Usage in templates:
//
//	{{ replace "$HOME" .homeDir $path }}
func fnReplace(old, new, s string) string {
	return strings.ReplaceAll(s, old, new)
}

// default returns def if value is empty, otherwise value.
//
// Usage in templates:
//
//	{{ $lang := index $s "qwen" "outputLanguage" | default "english" }}
func fnDefault(def, value any) any {
	if value == nil {
		return def
	}
	switch v := value.(type) {
	case string:
		if v == "" {
			return def
		}
	case bool:
		if !v {
			return def
		}
	case int, int8, int16, int32, int64:
		if v == 0 {
			return def
		}
	case float32, float64:
		if v == 0 {
			return def
		}
	case []any:
		if len(v) == 0 {
			return def
		}
	case map[string]any:
		if len(v) == 0 {
			return def
		}
	}
	return value
}
