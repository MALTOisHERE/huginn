package blogadmin

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// These helpers assume the frontmatter shape internal/publish.buildPage
// actually writes: a "---" line, "key: value" lines (strings double-quoted
// Go-style, lists as ["a", "b"], bools/dates bare), a closing "---" line.
// This is a targeted editor for that one known shape, not a general YAML
// frontmatter parser, deliberately: replacing a single line in place keeps
// the PR diff to the one field that actually changed.

// frontmatterBounds returns the line indices of the opening and closing
// "---" fence lines, or ok=false if the file doesn't have exactly that.
func frontmatterBounds(lines []string) (start, end int, ok bool) {
	first := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			if first == -1 {
				first = i
				continue
			}
			return first, i, true
		}
	}
	return 0, 0, false
}

func rawFieldValue(content, key string) string {
	lines := strings.Split(content, "\n")
	start, end, ok := frontmatterBounds(lines)
	if !ok {
		return ""
	}
	prefix := key + ": "
	for i := start + 1; i < end; i++ {
		if strings.HasPrefix(lines[i], prefix) {
			return strings.TrimSpace(strings.TrimPrefix(lines[i], prefix))
		}
	}
	return ""
}

func stringFieldValue(content, key string) string {
	raw := rawFieldValue(content, key)
	if unquoted, err := strconv.Unquote(raw); err == nil {
		return unquoted
	}
	return raw
}

func listFieldValue(content, key string) []string {
	raw := strings.TrimSpace(rawFieldValue(content, key))
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var result []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if unquoted, err := strconv.Unquote(part); err == nil {
			result = append(result, unquoted)
		} else {
			result = append(result, strings.Trim(part, `"`))
		}
	}
	return result
}

// replaceFrontmatterLine finds the line for key within the frontmatter
// fence and replaces it with newLine, leaving the rest of the file (the
// body, every other field) byte-for-byte unchanged.
func replaceFrontmatterLine(path, key, newLine string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	lines := strings.Split(string(data), "\n")
	start, end, ok := frontmatterBounds(lines)
	if !ok {
		return fmt.Errorf("%s: no frontmatter fence found", path)
	}
	prefix := key + ":"
	for i := start + 1; i < end; i++ {
		if strings.HasPrefix(lines[i], prefix) {
			lines[i] = newLine
			return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
		}
	}
	return fmt.Errorf("%s: frontmatter has no %q field", path, key)
}

func setRawField(path, key, value string) error {
	return replaceFrontmatterLine(path, key, fmt.Sprintf("%s: %s", key, value))
}

func setStringField(path, key, value string) error {
	return replaceFrontmatterLine(path, key, fmt.Sprintf("%s: %q", key, value))
}

func setListField(path, key string, values []string) error {
	return replaceFrontmatterLine(path, key, fmt.Sprintf("%s: %s", key, quoteList(values)))
}

func quoteList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf("%q", item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
