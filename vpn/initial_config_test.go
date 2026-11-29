package main

import (
	"errors"
	"testing"
)

func TestFreshRoleAccountNames(t *testing.T) {
	client, err := initialConfig(false, func() (string, error) {
		t.Fatal("a client must not depend on its computer name")
		return "", nil
	})
	if err != nil || client.PC != "" || client.Port != defaultPort || !validKey(pub(client.Secret)) {
		t.Fatalf("client initialization failed: %v", err)
	}
	for _, name := range []string{"EXAMPLE-1234567", "NAS", "차즘서버"} {
		server, err := initialConfig(true, func() (string, error) { return name, nil })
		if err != nil {
			t.Fatal(err)
		}
		grant, err := approve(&server, "CZ6R."+pub(client.Secret), []string{"192.168.1.2"}, "", defaultPort)
		if err != nil {
			t.Fatal(err)
		}
		received, err := parseGrant(grantCode(grant), pub(client.Secret))
		if err != nil || received.PC != name {
			t.Fatalf("server account domain did not reach the client: %v", err)
		}
	}
	missing := errors.New("name unavailable")
	if _, err := initialConfig(true, func() (string, error) { return "", missing }); !errors.Is(err, missing) {
		t.Fatal("an account domain read error must be reported")
	}
	for _, name := range []string{"", "role|other", "dc297cae-2e4a-45f0-a5c8-37173f09eef2"} {
		if _, err := initialConfig(true, func() (string, error) { return name, nil }); err == nil {
			t.Fatalf("accepted an invalid server account domain %q", name)
		}
	}
}
