package plugins

import (
	"os"
	"regexp"
	"strings"
)

// Managed AGENTS.md sections live between explicit markers:
//
//	<!-- BEGIN ywai:<id> -->
//	...
//	<!-- END ywai:<id> -->
//
// Trail's learnings rule is the only ywai-owned section today
// (trail_learnings.go). A hand-written copy of the same section (unmarked) is
// replaced by the managed block instead of being duplicated.

func sectionBlockRe(id string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)\n*<!-- BEGIN ywai:` + regexp.QuoteMeta(id) + ` -->.*?<!-- END ywai:` + regexp.QuoteMeta(id) + ` -->\n*`)
}

// UpsertAgentsSection writes body into path between markers named by id.
// The file is created if missing; an existing managed block is replaced in
// place and the rest of the file is untouched.
func UpsertAgentsSection(path, id, body string) error {
	content := ""
	if data, err := os.ReadFile(path); err == nil {
		content = string(data)
	}
	block := "<!-- BEGIN ywai:" + id + " -->\n" + body + "\n<!-- END ywai:" + id + " -->"
	re := sectionBlockRe(id)
	if re.MatchString(content) {
		content = re.ReplaceAllString(content, "\n"+block+"\n")
	} else {
		// A hand-written copy of the same section (unmarked) is replaced, not
		// duplicated: two copies of the same rule read as two rules.
		if unmarked, isDup := unmarkedDuplicate(content, body); isDup {
			content = unmarked
		}
		if strings.TrimSpace(content) == "" {
			content = block
		} else {
			content = strings.TrimRight(content, "\n") + "\n\n" + block + "\n"
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	return nil
}

// RemoveAgentsSection drops the block named by id, leaving the rest of the
// file untouched. A file without the block is left unmodified.
func RemoveAgentsSection(path, id string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	content := string(data)
	re := sectionBlockRe(id)
	if !re.MatchString(content) {
		return nil
	}
	out := strings.TrimSpace(re.ReplaceAllString(content, "\n"))
	if out == "" {
		return os.Remove(path)
	}
	return os.WriteFile(path, []byte(out+"\n"), 0o644)
}

// unmarkedDuplicate reports content with the duplicate body removed, and
// whether it was found. Match is on a heading line followed by the body's
// first paragraph.
func unmarkedDuplicate(content, body string) (string, bool) {
	body = strings.TrimSpace(body)
	if body == "" {
		return content, false
	}
	lines := strings.Split(body, "\n")
	if len(lines) == 0 {
		return content, false
	}
	heading := strings.TrimSpace(lines[0])
	if heading == "" || !strings.HasPrefix(heading, "##") {
		return content, false
	}
	idx := strings.Index(content, heading)
	if idx < 0 {
		return content, false
	}
	// Cut from the heading to the end of the paragraph that follows it.
	rest := content[idx:]
	paras := strings.SplitN(rest, "\n\n", 2)
	if len(paras) != 2 {
		return content, false
	}
	if !strings.Contains(paras[0], firstParagraph(lines)) {
		return content, false
	}
	return strings.TrimSpace(content[:idx]) + "\n\n" + strings.TrimSpace(paras[1]) + "\n", true
}

func firstParagraph(lines []string) string {
	for i := 1; i < len(lines); i++ {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}
