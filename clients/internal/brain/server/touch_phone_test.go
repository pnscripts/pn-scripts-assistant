package server

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

/*
 * Touch areas on a phone (interface 2.0 audit, 15.12.2026). "Why?" in the
 * status pill reaches 44px through a larger ::after; an ancestor that clips
 * (overflow, or the pill's cut corner drawn with clip-path) takes every touch
 * outside its own 22px, which a run in headless Chrome proved with
 * elementFromPoint 10px above and below the button.
 */

func TestWhyInTheStatusPillTakesAPhonesTouch(t *testing.T) {
	css, _ := assets.ReadFile("assets/css/console.css")
	s := string(css)

	// The button is 22px tall and its ::after starts inside its border
	// (about 1px): 13px out on each side makes at least 44px.
	after := regexp.MustCompile(`\[data-theme\] \.pill-why::after \{ content: ""; position: absolute; inset: -(\d+)px -2px; \}`).FindStringSubmatch(s)
	if after == nil {
		t.Fatal(`"Why?" has no larger touch area on a phone`)
	}

	if n, _ := strconv.Atoi(after[1]); 22+2*(n-1) < 44 {
		t.Errorf(`"Why?" reaches only %dpx of touch on a phone`, 22+2*(n-1))
	}

	// The phone's pill has no border and no background, so its cut corner
	// shows nothing; it must not clip the touch area either.
	phone := regexp.MustCompile(`\[data-theme\] \.topbar \.pill \{ border: 0; background: transparent;[^}]*\}`).FindString(s)
	if phone == "" || !strings.Contains(phone, "clip-path: none") {
		t.Errorf("on a phone the status pill still clips the touch area of \"Why?\": %q", phone)
	}

	if !strings.Contains(s, `[data-theme] .topbar .pill:has(.pill-why:not([hidden])) { overflow: visible; }`) {
		t.Error(`the pill's overflow clips the touch area of "Why?"`)
	}
}

// The recovery key's banner (shown once, ADR 0008): "Save it as a file" was
// 141x20 and "I have kept it" 93x28 on a phone.
func TestTheRecoveryBannersPressesAreBigEnoughOnAPhone(t *testing.T) {
	css, _ := assets.ReadFile("assets/css/console.css")

	rule := regexp.MustCompile(`(?s)@media \(max-width: 600px\) \{\s*\[data-theme\] \.recovery a, \[data-theme\] \.recovery button \{[^}]*\}`).FindString(string(css))
	if !strings.Contains(rule, "min-height: 44px") {
		t.Errorf("the recovery banner's link and button are under 44px on a phone: %q", rule)
	}
}
