package spec

import "testing"

func TestNormalizeNetworkValues(t *testing.T) {
	s := &Spec{}
	s.Spec.Signature.Inputs = []Parameter{
		{Name: "url", Type: "URL@1.x"},
		{Name: "timeout", Type: "Duration@1.x", Default: "30s"},
	}
	params := map[string]any{"url": "HTTPS://EXAMPLE.COM/a%20b", "timeout": "1m30.5s"}
	if err := NormalizeNetworkValues(s, params); err != nil {
		t.Fatal(err)
	}
	if params["url"] != "https://example.com/a%20b" || params["timeout"] != "1m30.5s" {
		t.Fatalf("unexpected normalized values: %v", params)
	}
	for _, bad := range []map[string]any{
		{"url": "/relative"},
		{"url": "ftp://example.com"},
		{"url": "https://example.com:99999"},
		{"url": "https://example.com", "timeout": "later"},
	} {
		if err := NormalizeNetworkValues(s, bad); err == nil {
			t.Errorf("accepted invalid parameters %v", bad)
		}
	}
}

func TestURLAttributeIPv6(t *testing.T) {
	const value = "https://[2001:db8::1]:8443/path"
	if host, port := URLAttribute(value, "host"), URLAttribute(value, "port"); host != "2001:db8::1" || port != "8443" {
		t.Fatalf("got host %q and port %q", host, port)
	}
}
