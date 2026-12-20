package models

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestTypes(t *testing.T) {
	for _, v := range Types {
		reflectType := reflect.TypeOf(v)
		t.Log(reflectType.String())
	}
}

func TestP2PCtrlAuthTokenJSON(t *testing.T) {
	// Empty AuthToken must be omitted for legacy wire compatibility.
	legacySrv := ReqNewP2PCtrlAsServer{ExternalIp: "1.2.3.4", ExternalPort: 1234}
	b, err := json.Marshal(legacySrv)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "AuthToken") {
		t.Fatalf("expected AuthToken to be omitted when empty, got %s", b)
	}

	// Non-empty AuthToken must round-trip cleanly on both messages.
	const tok = "0123456789abcdef0123456789abcdef"
	authSrv := ReqNewP2PCtrlAsServer{ExternalIp: "1.2.3.4", ExternalPort: 1234, AuthToken: tok}
	b, err = json.Marshal(authSrv)
	if err != nil {
		t.Fatal(err)
	}
	var decSrv ReqNewP2PCtrlAsServer
	if err := json.Unmarshal(b, &decSrv); err != nil {
		t.Fatal(err)
	}
	if decSrv.AuthToken != tok {
		t.Fatalf("ReqNewP2PCtrlAsServer AuthToken = %q, want %q", decSrv.AuthToken, tok)
	}

	authCli := ReqNewP2PCtrlAsClient{ExternalIp: "1.2.3.4", ExternalPort: 5678, AuthToken: tok}
	b, err = json.Marshal(authCli)
	if err != nil {
		t.Fatal(err)
	}
	var decCli ReqNewP2PCtrlAsClient
	if err := json.Unmarshal(b, &decCli); err != nil {
		t.Fatal(err)
	}
	if decCli.AuthToken != tok {
		t.Fatalf("ReqNewP2PCtrlAsClient AuthToken = %q, want %q", decCli.AuthToken, tok)
	}
}
