package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseThemeOverlaysDefaults(t *testing.T) {
	p := defaultPalette
	in := `# generated
name = "Omarchy"   # unknown keys are ignored

[colors]
text = "#c2c2b0"
primary = "#78824B" # trailing comment
future_key = "#000000"
`
	if err := parseTheme(strings.NewReader(in), &p); err != nil {
		t.Fatal(err)
	}
	if p.Text != "#c2c2b0" || p.Primary != "#78824B" {
		t.Errorf("keys not applied: %+v", p)
	}
	if p.Error != defaultPalette.Error {
		t.Errorf("unset key lost its default: %q", p.Error)
	}
}

func TestParseThemeRejectsBadColor(t *testing.T) {
	for _, in := range []string{`text = "red"`, `text = "#12345"`, `text: "#123456"`} {
		p := defaultPalette
		if err := parseTheme(strings.NewReader(in), &p); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}

func TestLoadTheme(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	p, err := loadTheme()
	if err != nil || p != defaultPalette {
		t.Fatalf("no file: got %+v, %v", p, err)
	}

	if err := os.MkdirAll(filepath.Join(dir, "pigeon"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A symlinked file, as a theme generator would leave it.
	real := filepath.Join(dir, "generated.toml")
	if err := os.WriteFile(real, []byte(`error = "#685742"`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(dir, "pigeon", "theme.toml")); err != nil {
		t.Fatal(err)
	}
	if p, err = loadTheme(); err != nil || p.Error != "#685742" || p.Text != defaultPalette.Text {
		t.Fatalf("symlinked file: got %+v, %v", p, err)
	}

	if err := os.WriteFile(real, []byte(`error = "oops"`), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, err = loadTheme(); err == nil || p != defaultPalette {
		t.Fatalf("bad file: got %+v, %v", p, err)
	}
}

func TestApplyPaletteRebuildsStyles(t *testing.T) {
	defer applyPalette(defaultPalette)
	p := defaultPalette
	p.Primary = "#010203"
	applyPalette(p)
	if r, g, b, _ := cUnread.RGBA(); r>>8 != 1 || g>>8 != 2 || b>>8 != 3 {
		t.Errorf("cUnread not rebuilt: %v", cUnread)
	}
	if r, _, _, _ := sNormal.GetBackground().RGBA(); r>>8 != 1 {
		t.Errorf("sNormal not rebuilt")
	}
}
