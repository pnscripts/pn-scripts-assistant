package server

import (
	"strings"
	"testing"
)

// Operations was the one view whose words started at the window's edge, at
// 0px on a desktop and on a phone, where every other view keeps 16px or
// more (interface 2.0 audit, 15.12.2026, measured in every view).
func TestOperationsKeepsItsWordsOffTheEdge(t *testing.T) {
	css, _ := assets.ReadFile("assets/css/console.css")

	if !strings.Contains(string(css), "[data-theme] .view-operations { padding: 16px 18px; }") {
		t.Error("the Operations view has no inset from the window's edge")
	}
}
