package blogadmin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// setTOMLParam replaces one field's value inside one top-level table of
// config/_default/params.toml, leaving every other line (comments, other
// tables, unrelated fields) untouched. Deliberately a targeted line
// replace, not a parse-and-reencode: a general TOML round-trip would drop
// this file's comments and could reformat sections nothing asked it to
// touch, which would make every PR noisy to review regardless of what
// actually changed. key must already be on allowedSiteParams; this
// function does not re-check that.
func setTOMLParam(blogPath, key, value string) error {
	table, field, ok := strings.Cut(key, ".")
	if !ok {
		return fmt.Errorf("site param key %q must be in table.field form", key)
	}

	path := filepath.Join(blogPath, "config", "_default", "params.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	lines := strings.Split(string(data), "\n")

	tableHeader := "[" + table + "]"
	tableStart := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == tableHeader {
			tableStart = i
			break
		}
	}
	if tableStart == -1 {
		return fmt.Errorf("%s: table %q not found", path, table)
	}

	fieldPrefix := field + " ="
	for i := tableStart + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "[") {
			break // into the next table: field isn't in this one
		}
		if strings.HasPrefix(trimmed, fieldPrefix) {
			lines[i] = fmt.Sprintf("%s = %q", field, value)
			return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
		}
	}
	return fmt.Errorf("%s: field %q not found in table %q", path, field, table)
}
