/*
 Copyright (C) 2026 fkzys <fkzys@proton.me>
                    https://github.com/fkzys/dotm

 SPDX-License-Identifier: AGPL-3.0-or-later

 You should have received a copy of the GNU Affero General Public License
 along with this program.  If not, see <https://www.gnu.org/licenses/>.
*/

package perms

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// PermRule is a single rule from the perms file.
type PermRule struct {
	Pattern string
	DirOnly bool   // trailing / in pattern means "directories only"
	Mode    string // "0644" or "" if skipped
	Owner   string // username or "" if skipped
	Group   string // group name or "" if skipped
	LineNum int
}

// ParseError is returned on malformed perms content.
type ParseError struct {
	LineNum int
	Message string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("line %d: %s", e.LineNum, e.Message)
}

const (
	DefaultDirMode  = "0755"
	DefaultFileMode = "0644"
)

var modeRe = regexp.MustCompile(`^0[0-7]{3}$`)

// Settings holds default modes and ownership for deployed paths.
type Settings struct {
	Dirs  string
	Files string
	Owner string
	Group string
}

// DefaultSettings returns fallback permission settings.
func DefaultSettings() Settings {
	return Settings{Dirs: DefaultDirMode, Files: DefaultFileMode}
}

// PermFile is parsed perms.tmpl content.
type PermFile struct {
	Settings    Settings
	Rules       []PermRule
	HasSections bool
}

// Parse parses perms file content with optional [settings] and [perms] sections.
// Rules without a section are accepted for legacy files.
//
// Rule format per line:
//
//	<glob-pattern>  <mode|->  <owner|->  <group|->
//
// Pattern ending with / matches directories only, while a pattern without it matches files only.
// - means "don't change this attribute".
func Parse(content string) (PermFile, error) {
	pf := PermFile{Settings: DefaultSettings()}
	section := ""

	for lineNum, rawLine := range strings.Split(content, "\n") {
		lineNum++ // 1-based
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.TrimSpace(line[1 : len(line)-1])
			switch name {
			case "settings", "perms":
				section = name
				pf.HasSections = true
				continue
			default:
				return pf, &ParseError{
					LineNum: lineNum,
					Message: fmt.Sprintf("unknown section %q", name),
				}
			}
		}

		if section == "settings" {
			if err := parseSetting(&pf.Settings, lineNum, line); err != nil {
				return pf, err
			}
			continue
		}

		rule, err := parseRule(lineNum, rawLine, line)
		if err != nil {
			return pf, err
		}
		pf.Rules = append(pf.Rules, rule)
	}

	return pf, nil
}

// ParseRules parses perms file content into a list of rules.
func ParseRules(content string) ([]PermRule, error) {
	pf, err := Parse(content)
	if err != nil {
		return nil, err
	}
	return pf.Rules, nil
}

func parseSetting(s *Settings, lineNum int, line string) error {
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return &ParseError{
			LineNum: lineNum,
			Message: fmt.Sprintf("invalid setting %q, expected key=value", line),
		}
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)

	switch key {
	case "dirs":
		if err := validateMode(lineNum, value); err != nil {
			return err
		}
		s.Dirs = value
	case "files":
		if err := validateMode(lineNum, value); err != nil {
			return err
		}
		s.Files = value
	case "owner":
		if err := validateIdentity(lineNum, "owner", value); err != nil {
			return err
		}
		s.Owner = value
	case "group":
		if err := validateIdentity(lineNum, "group", value); err != nil {
			return err
		}
		s.Group = value
	default:
		return &ParseError{
			LineNum: lineNum,
			Message: fmt.Sprintf("unknown setting %q", key),
		}
	}
	return nil
}

func validateMode(lineNum int, modeStr string) error {
	if !modeRe.MatchString(modeStr) {
		return &ParseError{
			LineNum: lineNum,
			Message: fmt.Sprintf(
				"invalid mode %q, expected 4-digit octal such as 0644",
				modeStr),
		}
	}
	return nil
}

func validateIdentity(lineNum int, kind, value string) error {
	if value == "" || strings.ContainsAny(value, " \t/") {
		return &ParseError{
			LineNum: lineNum,
			Message: fmt.Sprintf("invalid %s %q", kind, value),
		}
	}
	return nil
}

func validatePattern(lineNum int, pattern string) error {
	if filepath.IsAbs(pattern) {
		return &ParseError{
			LineNum: lineNum,
			Message: fmt.Sprintf("absolute pattern %q is not allowed", pattern),
		}
	}
	for _, part := range strings.Split(pattern, "/") {
		if part == ".." {
			return &ParseError{
				LineNum: lineNum,
				Message: fmt.Sprintf("pattern %q must not contain '..'", pattern),
			}
		}
	}
	return nil
}

func parseRule(lineNum int, rawLine, line string) (PermRule, error) {
	parts := strings.Fields(line)
	if len(parts) != 4 {
		return PermRule{}, &ParseError{
			LineNum: lineNum,
			Message: fmt.Sprintf(
				"expected 4 fields (pattern mode owner group), got %d: %q",
				len(parts), rawLine),
		}
	}

	pattern, modeStr, ownerStr, groupStr := parts[0], parts[1], parts[2], parts[3]

	var mode string
	if modeStr != "-" {
		if err := validateMode(lineNum, modeStr); err != nil {
			return PermRule{}, err
		}
		mode = modeStr
	}

	var owner string
	if ownerStr != "-" {
		if err := validateIdentity(lineNum, "owner", ownerStr); err != nil {
			return PermRule{}, err
		}
		owner = ownerStr
	}
	var group string
	if groupStr != "-" {
		if err := validateIdentity(lineNum, "group", groupStr); err != nil {
			return PermRule{}, err
		}
		group = groupStr
	}

	dirOnly := strings.HasSuffix(pattern, "/")
	pattern = strings.TrimRight(pattern, "/")

	if pattern == "" {
		return PermRule{}, &ParseError{
			LineNum: lineNum,
			Message: "empty pattern",
		}
	}
	if err := validatePattern(lineNum, pattern); err != nil {
		return PermRule{}, err
	}

	return PermRule{
		Pattern: pattern,
		DirOnly: dirOnly,
		Mode:    mode,
		Owner:   owner,
		Group:   group,
		LineNum: lineNum,
	}, nil
}
