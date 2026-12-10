package jsuri

import "testing"

const loneSurrogate = "\xed\xa0\x80"

func TestEncodingEscapesAsJsUriDoes(t *testing.T) {
	cases := []struct {
		encode   func(string) (string, bool)
		input    string
		expected string
	}{
		{EncodeURIComponent, "a b&c=d/é", "a%20b%26c%3Dd%2F%C3%A9"},
		{EncodeURIComponent, "!'()*-_.~", "%21%27%28%29%2a-_.~"},
		{EncodeURIComponent, "😀", "%F0%9F%98%80"},
		{EncodeFormURLComponent, "a b+c", "a+b%2Bc"},
		{EncodeURI, "http://x.y/a b?q=[1]#f", "http://x.y/a%20b?q=[1]#f"},
		{EncodeURI, "!'()*", "!'()*"},
	}
	for _, c := range cases {
		if got, ok := c.encode(c.input); !ok || got != c.expected {
			t.Errorf("%q: got %q, %v; expected %q", c.input, got, ok, c.expected)
		}
	}
	for _, encode := range []func(string) (string, bool){EncodeURIComponent, EncodeFormURLComponent, EncodeURI} {
		if _, ok := encode("a" + loneSurrogate); ok {
			t.Errorf("a lone surrogate throws a URIError")
		}
	}
}

func TestDecodingReadsUtf8EscapesAsJavaScriptDoes(t *testing.T) {
	cases := []struct {
		decode   func(string) (string, bool)
		input    string
		expected string
	}{
		{DecodeURIComponent, "%e2%82%AC%20x", "€ x"},
		{DecodeURIComponent, "%F0%9F%98%80", "😀"},
		{DecodeURIComponent, "%23%2F", "#/"},
		{DecodeURI, "%23%2f%41", "%23%2fA"},
		{DecodeFormURLComponent, "a+b%2B", "a b+"},
		{DecodeURIComponent, loneSurrogate + "%41", loneSurrogate + "A"},
	}
	for _, c := range cases {
		if got, ok := c.decode(c.input); !ok || got != c.expected {
			t.Errorf("%q: got %q, %v; expected %q", c.input, got, ok, c.expected)
		}
	}
	for _, malformed := range []string{"%", "%4", "%zz", "%E2%82", "%E2%82%41", "%C0%80", "%ED%A0%80", "%F4%90%80%80", "%80", "%FF"} {
		if got, ok := DecodeURIComponent(malformed); ok {
			t.Errorf("%q throws a URIError, got %q", malformed, got)
		}
	}
}
