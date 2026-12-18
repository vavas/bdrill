package gateway

import "testing"

func TestResolveTenant(t *testing.T) {
	exact := map[string]string{
		"shop1.example.com": "tenant-a",
	}

	if got, ok := ResolveTenant("shop1.example.com", exact, "bdrill.local"); !ok || got != "tenant-a" {
		t.Fatalf("exact map: got %q ok=%v", got, ok)
	}
	if got, ok := ResolveTenant("Shop1.Example.Com:443", exact, ""); !ok || got != "tenant-a" {
		t.Fatalf("host+port: got %q ok=%v", got, ok)
	}
	if got, ok := ResolveTenant("acme.bdrill.local", nil, "bdrill.local"); !ok || got != "acme" {
		t.Fatalf("subdomain: got %q ok=%v", got, ok)
	}
	if _, ok := ResolveTenant("bdrill.local", nil, "bdrill.local"); ok {
		t.Fatal("apex must not resolve")
	}
	if _, ok := ResolveTenant("a.b.bdrill.local", nil, "bdrill.local"); ok {
		t.Fatal("multi-label subdomain must not resolve")
	}
}
