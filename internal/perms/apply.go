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
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

// PermAction is a computed permission action for a single target path.
type PermAction struct {
	Path  string
	Mode  int    // -1 if not set
	Owner string // "" if not set
	Group string // "" if not set
	Rule  *PermRule
}

type ruleMatcher struct {
	rule  *PermRule
	regex func(string) bool
}

func compileMatchers(rules []PermRule) []ruleMatcher {
	matchers := make([]ruleMatcher, len(rules))
	for i := range rules {
		r := &rules[i]
		pattern := r.Pattern
		matchers[i] = ruleMatcher{
			rule:  r,
			regex: func(path string) bool { return MatchGlob(pattern, path) },
		}
	}
	return matchers
}

func matchRule(matchers []ruleMatcher, rel string, dir bool) *PermRule {
	var matched *PermRule
	for _, m := range matchers {
		if m.rule.DirOnly && !dir {
			continue
		}
		if !m.rule.DirOnly && dir {
			continue
		}
		if m.regex(rel) {
			matched = m.rule
		}
	}
	return matched
}

func normalizeDest(destDir string) string {
	if destDir == "" {
		return ""
	}
	cleaned := filepath.Clean(destDir)
	if cleaned == "/" {
		return "/"
	}
	return strings.TrimRight(cleaned, "/")
}

func relativePath(destDir, target string) (string, bool) {
	if destDir == "" || target == destDir {
		return "", false
	}
	rel, err := filepath.Rel(destDir, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func parseRuleMode(modeStr string) int {
	if modeStr == "" {
		return -1
	}
	parsed, err := strconv.ParseInt(modeStr, 8, 32)
	if err != nil {
		return -1
	}
	return int(parsed)
}

// ComputeActions determines what permission changes to apply.
// Last matching rule wins. isDirFunc is injectable for testing.
func ComputeActions(
	rules []PermRule,
	managedPaths []string,
	destDir string,
	isDirFunc func(string) bool,
) []PermAction {
	if isDirFunc == nil {
		isDirFunc = isDir
	}

	destDir = normalizeDest(destDir)
	matchers := compileMatchers(rules)

	var actions []PermAction

	for _, target := range managedPaths {
		if isSymlink(target) {
			continue
		}
		rel, ok := relativePath(destDir, target)
		if !ok {
			continue
		}
		dir := isDirFunc(target)

		matched := matchRule(matchers, rel, dir)
		if matched == nil {
			continue
		}

		actions = append(actions, PermAction{
			Path:  target,
			Mode:  parseRuleMode(matched.Mode),
			Owner: matched.Owner,
			Group: matched.Group,
			Rule:  matched,
		})
	}

	return actions
}

// ComputeActionsWithDefaults applies settings defaults to managed paths and
// overrides them with matching rules. Root-level directories under dest "/"
// are left untouched unless an explicit rule matches them.
func ComputeActionsWithDefaults(
	rules []PermRule,
	settings Settings,
	managedPaths []string,
	destDir string,
	isDirFunc func(string) bool,
) []PermAction {
	if isDirFunc == nil {
		isDirFunc = isDir
	}

	if settings.Dirs == "" {
		settings.Dirs = DefaultDirMode
	}
	if settings.Files == "" {
		settings.Files = DefaultFileMode
	}

	destDir = normalizeDest(destDir)
	matchers := compileMatchers(rules)

	var actions []PermAction
	for _, target := range managedPaths {
		if isSymlink(target) {
			continue
		}
		rel, ok := relativePath(destDir, target)
		if !ok {
			continue
		}
		dir := isDirFunc(target)

		matched := matchRule(matchers, rel, dir)
		if matched == nil && destDir == "/" && dir && !strings.Contains(rel, "/") {
			continue
		}

		modeStr := settings.Files
		if dir {
			modeStr = settings.Dirs
		}
		owner := settings.Owner
		group := settings.Group

		if matched != nil {
			modeStr = matched.Mode
			owner = matched.Owner
			group = matched.Group
		}

		actions = append(actions, PermAction{
			Path:  target,
			Mode:  parseRuleMode(modeStr),
			Owner: owner,
			Group: group,
			Rule:  matched,
		})
	}

	return actions
}

// ApplyActions applies permission actions to the filesystem.
// Returns (allOK, errors). Continues on individual failures.
func ApplyActions(actions []PermAction, dryRun bool) (bool, []string) {
	var errors []string

	for _, a := range actions {
		if isSymlink(a.Path) {
			continue
		}
		if dryRun {
			fmt.Println(FormatAction(a))
			continue
		}

		if a.Mode >= 0 {
			if err := os.Chmod(a.Path, os.FileMode(a.Mode)); err != nil {
				errors = append(errors, fmt.Sprintf("chmod %04o %s: %v", a.Mode, a.Path, err))
			}
		}

		if a.Owner != "" || a.Group != "" {
			uid := -1
			gid := -1

			if a.Owner != "" {
				id, err := ResolveUID(a.Owner)
				if err != nil {
					errors = append(errors, fmt.Sprintf("chown %s:%s %s: %v", a.Owner, a.Group, a.Path, err))
					continue
				}
				uid = id
			}

			if a.Group != "" {
				id, err := ResolveGID(a.Group)
				if err != nil {
					errors = append(errors, fmt.Sprintf("chown %s:%s %s: %v", a.Owner, a.Group, a.Path, err))
					continue
				}
				gid = id
			}

			if err := os.Chown(a.Path, uid, gid); err != nil {
				errors = append(errors, fmt.Sprintf("chown %s:%s %s: %v", a.Owner, a.Group, a.Path, err))
			}
		}
	}

	return len(errors) == 0, errors
}

// FormatAction renders an action as "mode owner:group path",
// with - for attributes that are left unchanged.
func FormatAction(a PermAction) string {
	modeStr := "-"
	if a.Mode >= 0 {
		modeStr = fmt.Sprintf("%04o", a.Mode)
	}
	ownerStr := a.Owner
	if ownerStr == "" {
		ownerStr = "-"
	}
	groupStr := a.Group
	if groupStr == "" {
		groupStr = "-"
	}
	return fmt.Sprintf("%s %s:%s %s", modeStr, ownerStr, groupStr, a.Path)
}

func isDir(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink != 0
}

// ResolveUID resolves an owner field to a numeric uid.
// A decimal number is used as-is, anything else is looked up as a user name.
func ResolveUID(owner string) (int, error) {
	if n, err := strconv.Atoi(owner); err == nil {
		if n < 0 {
			return 0, fmt.Errorf("invalid uid %q", owner)
		}
		return n, nil
	}

	u, err := user.Lookup(owner)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(u.Uid)
	if err != nil {
		return 0, fmt.Errorf("invalid uid %q for user %q", u.Uid, owner)
	}
	return parsed, nil
}

// ResolveGID resolves a group field to a numeric gid.
// A decimal number is used as-is, anything else is looked up as a group name.
func ResolveGID(group string) (int, error) {
	if n, err := strconv.Atoi(group); err == nil {
		if n < 0 {
			return 0, fmt.Errorf("invalid gid %q", group)
		}
		return n, nil
	}

	g, err := user.LookupGroup(group)
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(g.Gid)
	if err != nil {
		return 0, fmt.Errorf("invalid gid %q for group %q", g.Gid, group)
	}
	return parsed, nil
}
