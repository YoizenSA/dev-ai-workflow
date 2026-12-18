package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ParseJSONC parses JSON or JSONC bytes, stripping comments when jsonc is
// true. Exported so packages that already hold the file bytes (the mcp
// agent-config reader) reuse this lenient parser instead of plain
// json.Unmarshal.
func ParseJSONC(data []byte, jsonc bool) (map[string]any, error) {
	clean := string(data)
	if jsonc {
		clean = stripJSONCComments(clean)
	}

	var root map[string]any
	if err := json.Unmarshal([]byte(clean), &root); err != nil {
		return nil, err
	}
	return root, nil
}

// ReadJSONC reads a JSON or JSONC file, stripping comments if the extension is .jsonc.
func ReadJSONC(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	root, err := ParseJSONC(data, strings.HasSuffix(path, ".jsonc"))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return root, nil
}

// WriteJSONC writes a map as JSON (always without comments) to the given path.
// The write is atomic (temp file + rename) because files such as
// ~/.claude.json are rewritten by their host concurrently; the existing file
// mode is kept (0644 for a new file) and an unchanged file is not touched.
func WriteJSONC(path string, root map[string]any) error {
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	data = append(data, '\n')
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
			return nil
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// FindJSONCPath returns {name}.jsonc if it exists, otherwise {name}.json.
func FindJSONCPath(dir, name string) string {
	jsonc := filepath.Join(dir, name+".jsonc")
	if _, err := os.Stat(jsonc); err == nil {
		return jsonc
	}
	return filepath.Join(dir, name+".json")
}

func stripJSONCComments(input string) string {
	var out strings.Builder
	inString := false
	escape := false
	i := 0
	for i < len(input) {
		c := input[i]

		if inString {
			if escape {
				escape = false
			} else if c == '\\' {
				escape = true
			} else if c == '"' {
				inString = false
			}
			out.WriteByte(c)
			i++
			continue
		}

		if c == '"' {
			inString = true
			out.WriteByte(c)
			i++
			continue
		}

		// Check for comments
		if c == '/' && i+1 < len(input) {
			next := input[i+1]
			if next == '/' {
				// Line comment: skip to end of line
				for i < len(input) && input[i] != '\n' {
					i++
				}
				continue
			} else if next == '*' {
				// Block comment: skip to */
				i += 2
				for i < len(input) {
					if input[i] == '*' && i+1 < len(input) && input[i+1] == '/' {
						i += 2
						break
					}
					i++
				}
				continue
			}
		}

		out.WriteByte(c)
		i++
	}

	return out.String()
}
