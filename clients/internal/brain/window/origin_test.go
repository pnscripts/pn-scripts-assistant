package window

import "testing"

func TestOnlyTheProgramsOwnAddressStaysInTheWindow(t *testing.T) {
	own := "http://127.0.0.1:8815/"

	for _, same := range []string{"http://127.0.0.1:8815/#chat", "http://127.0.0.1:8815/settings?x=1", "HTTP://127.0.0.1:8815"} {
		if !sameOrigin(own, same) {
			t.Errorf("%s was sent out of the window", same)
		}
	}

	for _, other := range []string{
		"http://127.0.0.1:8816/", "https://127.0.0.1:8815/", "http://localhost:8815/",
		"https://example.com/", "file:///C:/Users/ana/x.html", "about:blank", "javascript:alert(1)", "",
	} {
		if sameOrigin(own, other) {
			t.Errorf("%s would stay in the window", other)
		}
	}
}

func TestOnlyAnAddressTheProgramOpenedStays(t *testing.T) {
	own := []string{"http://127.0.0.1:8815/setup", "http://127.0.0.1:8816/"}

	for _, mine := range []string{
		"http://127.0.0.1:8815/", "http://127.0.0.1:8816/#chat", "http://127.0.0.1:8816/api/diary/export",
		"blob:http://127.0.0.1:8816/0b0c8a1e-6f0e-4c6e-9d3c-1f2a3b4c5d6e",
	} {
		if !staysHere(own, mine) {
			t.Errorf("%s was refused, and it is the program's own", mine)
		}
	}

	for _, other := range []string{
		"http://127.0.0.1:8817/", "https://127.0.0.1:8816/", "http://localhost:8816/", "http://127.0.0.1:8816@evil.test/",
		"http://127.0.0.1.evil.test:8816/", "https://example.com/", "blob:https://example.com/0b0c8a1e", "blob:null/0b0c8a1e",
		"file:///etc/passwd", "about:blank", "data:text/html,<p>x", "javascript:alert(1)", "//example.com/", "",
	} {
		if staysHere(own, other) {
			t.Errorf("%s would stay in the window", other)
		}
	}

	if staysHere(nil, "http://127.0.0.1:8816/") {
		t.Error("with nothing opened yet, an address stayed")
	}

	for address, web := range map[string]bool{
		"https://example.com/a?b=c": true, "HTTP://example.com": true,
		"file:///etc/passwd": false, "javascript:alert(1)": false, "mailto:a@example.com": false, "about:blank": false, "": false, "example.com": false,
	} {
		if isWeb(address) != web {
			t.Errorf("%q: a browser's address is %v", address, !web)
		}
	}
}
