package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(dir, "..", ".."))
}

func readSkillMD(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "SKILL.md"))
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}
	return string(b)
}

func extractFrontmatter(t *testing.T, doc string) string {
	t.Helper()
	if !strings.HasPrefix(doc, "---\n") {
		t.Fatalf("SKILL.md must begin with YAML frontmatter")
	}
	rest := doc[4:]
	end := strings.Index(rest, "\n---\n")
	if end == -1 {
		t.Fatalf("SKILL.md frontmatter missing closing ---")
	}
	return rest[:end]
}

func TestSkillFrontmatterFollowsAgentSkillsSpec(t *testing.T) {
	doc := readSkillMD(t)
	fm := extractFrontmatter(t, doc)

	allowedTop := map[string]bool{
		"name":          true,
		"description":   true,
		"license":       true,
		"compatibility": true,
		"metadata":      true,
		"allowed-tools": true,
	}

	var descLines []string
	inDesc := false
	hasName := false
	for _, line := range strings.Split(fm, "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			inDesc = false
			key := strings.SplitN(line, ":", 2)[0]
			if !allowedTop[key] {
				t.Errorf("disallowed top-level frontmatter key %q", key)
			}
			if key == "name" {
				val := strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
				if val != "procare-cli" {
					t.Errorf("expected name: procare-cli, got %q", val)
				}
				hasName = true
			}
			if key == "description" {
				inDesc = true
			}
		} else if inDesc {
			descLines = append(descLines, strings.TrimSpace(line))
		}
	}
	if !hasName {
		t.Errorf("SKILL.md missing name field")
	}
	desc := strings.Join(descLines, " ")
	if len(desc) == 0 || len(desc) > 1024 {
		t.Errorf("description length must be 1..1024, got %d", len(desc))
	}
	for _, mustMention := range []string{"token cache", "config.json", "media"} {
		if !strings.Contains(strings.ToLower(desc), mustMention) {
			t.Errorf("SKILL.md description must disclose local write %q", mustMention)
		}
	}
}

func TestSkillDocAdvertisesEveryEnvVar(t *testing.T) {
	doc := readSkillMD(t)
	for _, v := range []string{EnvEmail, EnvPassword, EnvDefaultKid, EnvConfig, EnvTokenCache, EnvAllowSend} {
		if !strings.Contains(doc, v) {
			t.Errorf("SKILL.md does not document env var %s", v)
		}
	}
}

func TestSkillFrontmatterFormatsDotenvAsCode(t *testing.T) {
	fm := extractFrontmatter(t, readSkillMD(t))
	bareDotEnv := regexp.MustCompile("(?m)(^|[^`\\w])\\.env(\\s|$|['\"])")
	if bareDotEnv.MatchString(fm) {
		t.Errorf("SKILL.md frontmatter must format `.env` in backticks to avoid PE3 scanner false positives")
	}
}

func TestSkillDocPromisesNoShellOut(t *testing.T) {
	root := repoRoot(t)
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.Walk(filepath.Join(root, dir), func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			if strings.Contains(string(b), `"os/exec"`) {
				t.Errorf("%s imports os/exec — procare-cli must never shell out", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgentDocsRequireExplicitRequestBeforeReadingOrSending(t *testing.T) {
	root := repoRoot(t)
	for _, rel := range []string{"SKILL.md", filepath.Join("docs", "MACHINE_CONTRACT.md")} {
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		lower := strings.ToLower(string(b))
		if !strings.Contains(lower, "explicit") || !strings.Contains(lower, "--dry-run") {
			t.Errorf("%s must require explicit user request and --dry-run preview before sending", rel)
		}
	}
}
