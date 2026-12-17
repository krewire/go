package book

import (
	"strings"
	"testing"
)

func TestParseFrontmatterAndLines(t *testing.T) {
	raw := []byte("\n\n---\ntitle: T\nvideo:\n  provider: youtube\n  id: abc\n---\n# Body\n")
	var m struct {
		Title string `yaml:"title"`
	}
	body, err := ParseFrontmatter(raw, &m)
	if err != nil || m.Title != "T" || string(body) != "# Body\n" {
		t.Fatalf("%q %+v %v", body, m, err)
	}
	for path, want := range map[string]int{"title": 4, "video": 5, "video.provider": 6, "video.id": 7, "video.nope": 5, "nope": 0} {
		if got := FrontmatterLine(raw, strings.Split(path, ".")...); got != want {
			t.Errorf("%s: line %d, want %d", path, got, want)
		}
	}
	if _, err := ParseFrontmatter([]byte("---\ntitle: [\n---\n"), &m); err == nil {
		t.Error("broken YAML must be an error")
	}
	if body, _ := ParseFrontmatter([]byte("# No frontmatter"), &m); string(body) != "# No frontmatter" {
		t.Error("body without frontmatter changed")
	}
	if slug, order, ok := ContentName("10-connect-payments.md"); slug != "connect-payments" || order != 10 || !ok {
		t.Errorf("ContentName: %s %d %v", slug, order, ok)
	}
	if _, _, ok := ContentName("faq.md"); ok {
		t.Error("no prefix must report ok=false")
	}
}
