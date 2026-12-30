package theme

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseTheme(t *testing.T) {
	input := "conf t\ncolor enable\ncolor prompt-hostname #Aa11Ff\ncolor message-error bright-red\nend\n"
	got, err := Parse(strings.NewReader(input))
	if err != nil || !reflect.DeepEqual(got, map[string]string{"prompt-hostname": "#aa11ff", "message-error": "bright-red"}) {
		t.Fatalf("palette = %v, %v", got, err)
	}
	for _, invalid := range []string{
		"", "color unknown red", "color prompt-hostname #123", "color prompt-hostname #zz0000",
		"color prompt-hostname orange", "color prompt-hostname red\ncolor prompt-hostname blue", "hostname EVIL", "no color prompt-hostname",
	} {
		if _, err := Parse(strings.NewReader(invalid)); err == nil {
			t.Errorf("accepted invalid theme %q", invalid)
		}
	}
}

func TestThemePath(t *testing.T) {
	if got, err := Path("FLASH:THEMES/my-dark.theme"); err != nil || got != "my-dark.theme" {
		t.Fatalf("valid path = %q, %v", got, err)
	}
	for _, invalid := range []string{
		"", "natt", "flash:themes/natt", "flash:themes/.theme", "flash:themes/../outside.theme",
		"flash:themes/subdir/theme.theme", "flash:themes/..\\outside.theme", "flash:themes/.hidden.theme",
		"flash:themes/natt.config", "flash:/themes/natt.theme",
	} {
		if _, err := Path(invalid); err == nil {
			t.Errorf("accepted invalid path %q", invalid)
		}
	}
}
