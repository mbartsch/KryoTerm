package main

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestSavedConnectionAndForward(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = store.Update(func(data *Data) error {
		data.Hosts = append(data.Hosts, Host{ID: "server", Protocol: ProtocolSSH, Address: "example.test", Port: 2222, Username: "user"})
		data.Rules = append(data.Rules, Rule{ID: "forward", Kind: "Local", HostID: "server", BindPort: 8010, DestHost: "::1", DestPort: 80})
		data.KnownHosts = append(data.KnownHosts, KnownHost{Host: "example.test", Port: 2222})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w := &workspace{store: store, ctx: context.Background()}
	options := sessionOptions{RuleID: "forward"}
	if err := w.prepareSession(&options); err != nil {
		t.Fatal(err)
	}
	if options.Destination != "user@example.test" || !options.hasPinnedHost() {
		t.Fatalf("unexpected connection target: %+v", options)
	}
	program, args, err := options.command()
	if err != nil || program != "ssh" || !strings.Contains(strings.Join(args, " "), "-L 127.0.0.1:8010:[::1]:80") {
		t.Fatalf("unexpected forwarding invocation: %s %v %v", program, args, err)
	}
	invalid := Rule{Kind: "Dynamic", BindAddress: "bad host", BindPort: 8010}
	if args, err := forwardingArgs(invalid); err == nil {
		t.Fatalf("accepted invalid bind: %v", args)
	}
}

func TestLibraryHostRoundTrip(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w := &workspace{store: store}
	data, err := w.saveCollection("hosts", []byte(`{"protocol":"Telnet","address":"example.test","label":"Test","port":23}`))
	if err != nil || len(data.Hosts) != 1 {
		t.Fatalf("create failed: %v", err)
	}
	if stored, ok := store.Host(data.Hosts[0].ID); !ok || !reflect.DeepEqual(stored, data.Hosts[0]) {
		t.Fatalf("saved host differs from the returned one: %+v", stored)
	}
	if _, _, err := w.editCollection(http.MethodDelete, "hosts", data.Hosts[0].ID, nil); err != nil || len(store.Snapshot().Hosts) != 0 {
		t.Fatalf("delete failed: %v", err)
	}
}

func TestGenerateEd25519Key(t *testing.T) {
	entry, encoded, err := generateKey("Ed25519", "test fixture")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := decodePuttyKey(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(entry.Public, "ssh-ed25519 ") || !strings.HasPrefix(parsed.public, "ssh-ed25519 ") {
		t.Fatalf("unexpected public key type")
	}
}
