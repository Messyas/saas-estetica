package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppearanceAccentOptions(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{Account: true})
	for _, accent := range []string{"lime", "blue", "pink", "yellow", "purple", "teal", "orange", "graphite", "red", "wine", "indigo", "brown"} {
		if !strings.Contains(w.Body.String(), `name="accent" value="`+accent+`"`) {
			t.Errorf("missing accent option %s", accent)
		}
	}
}

func TestAccentSurfaceStates(t *testing.T) {
	css, err := files.ReadFile("assets/ui.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, accent := range []string{"purple", "teal", "orange", "graphite", "red", "wine", "indigo", "brown"} {
		for _, prefix := range []string{":root[data-accent=", ":root[data-theme=dark][data-accent="} {
			selector := prefix + accent + "]{"
			_, rules, found := strings.Cut(string(css), selector)
			if !found {
				t.Errorf("missing palette %s", selector)
				continue
			}
			rules, _, _ = strings.Cut(rules, "}")
			for _, token := range []string{"surface-subtle", "surface-hover", "line", "line-strong", "control", "control-hover"} {
				if !strings.Contains(rules, "--"+token+":") {
					t.Errorf("%s is missing %s", selector, token)
				}
			}
		}
	}
}
