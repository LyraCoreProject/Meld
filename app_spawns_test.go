package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"Meld/internal/stdb"
	"Meld/internal/vmangos"
)

func TestLyraEditsUnreachable(t *testing.T) {
	dial := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	for _, cause := range []error{dial, &net.OpError{Op: "proxyconnect", Err: dial}, &net.DNSError{Err: "no such host"}} {
		err := fmt.Errorf("spacetimedb: %w", &url.Error{Op: "Post", Err: cause})
		for _, sql := range []string{"", "recorded before dial"} {
			got, failure := lyraSpawnResult(vmangos.Result{SQL: sql}, err)
			if failure != nil || !strings.Contains(got.SpawnRefused, "Realm is not reachable") {
				t.Errorf("dial failure %v with record %q: %+v, %v", cause, sql, got, failure)
			}
		}
	}
}

func TestLyraEditsUnknownOnlyAfterWrite(t *testing.T) {
	for _, err := range []error{io.ErrUnexpectedEOF, &net.OpError{Op: "read", Err: io.EOF}, &stdb.HTTPError{StatusCode: http.StatusBadGateway}, &stdb.HTTPError{StatusCode: http.StatusGatewayTimeout}} {
		before, failure := lyraSpawnResult(vmangos.Result{}, err)
		if failure != nil || before.SpawnRefused == "" {
			t.Errorf("lookup failure %v should keep edits pending", err)
		}
		after, failure := lyraSpawnResult(vmangos.Result{SQL: "recorded before dial"}, err)
		if !errors.Is(failure, err) || after.SpawnRefused != "" {
			t.Errorf("lost reply %v should force a reload", err)
		}
	}
}
