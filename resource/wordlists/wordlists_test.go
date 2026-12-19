package wordlists

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCountsMatchEmbeddedFiles(t *testing.T) {
	cases := []struct {
		kind Kind
		want int
	}{
		{Common, 391},
		{API, 964},
		{Subdomains, 453},
		{Params, 949},
	}
	for _, c := range cases {
		if got := Count(c.kind); got != c.want {
			t.Errorf("Count(%q) = %d, want %d", c.kind, got, c.want)
		}
		if got := len(Lines(c.kind)); got != c.want {
			t.Errorf("len(Lines(%q)) = %d, want %d", c.kind, got, c.want)
		}
	}
}

func TestLinesAreClean(t *testing.T) {
	for _, k := range []Kind{Common, API, Subdomains, Params} {
		for _, s := range Lines(k) {
			if s == "" {
				t.Errorf("%s: empty entry", k)
			}
			if s != strings.TrimSpace(s) {
				t.Errorf("%s: entry %q has surrounding whitespace", k, s)
			}
		}
	}
}

func TestUnknownKindReturnsNil(t *testing.T) {
	if got := Lines("nope"); got != nil {
		t.Fatalf("Lines(unknown) = %v, want nil", got)
	}
	if got := Count("nope"); got != 0 {
		t.Fatalf("Count(unknown) = %d, want 0", got)
	}
}

func TestWriteTo(t *testing.T) {
	dir := t.TempDir()
	paths, err := WriteTo(dir)
	if err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if len(paths) != 4 {
		t.Fatalf("WriteTo wrote %d files, want 4", len(paths))
	}
	for _, k := range []Kind{Common, API, Subdomains, Params} {
		name := string(k) + ".txt"
		p := filepath.Join(dir, name)
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if len(data) == 0 {
			t.Errorf("%s written empty", name)
		}
	}
}

func TestWriteToCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "wordlists")
	if _, err := WriteTo(dir); err != nil {
		t.Fatalf("WriteTo(create dir): %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("dir not created: %v", err)
	}
}
