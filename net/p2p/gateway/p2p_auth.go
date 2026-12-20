package gateway

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/OpenIoTHub/utils/v2/models"
	"github.com/OpenIoTHub/utils/v2/msg"
)

const (
	// AuthZonePrefix is placed in net.UDPAddr.Zone to carry the gateway's 32-hex auth token
	// on upgraded legacy P2P handshakes (PROTOCOL.md §8.4).
	AuthZonePrefix = "oih-auth:"

	p2pAuthTimeout = 5 * time.Second
)

func generateAuthToken() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func constantTimeEqual(a, b string) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// directAuthAsListener performs mutual DirectAuth on a KCP stream where the gateway is
// the listener: reads DirectAuth(clientToken) and replies DirectAuthOk(gwToken).
func directAuthAsListener(conn net.Conn, expectedClientToken, gwToken string) error {
	if err := conn.SetDeadline(time.Now().Add(p2pAuthTimeout)); err != nil {
		return err
	}
	rawMsg, err := msg.ReadMsg(conn)
	if err != nil {
		return fmt.Errorf("read DirectAuth: %w", err)
	}
	resp, ok := rawMsg.(*models.JsonResponse)
	if !ok || resp.Code != 0 || resp.Msg != "DirectAuth" || !constantTimeEqual(resp.Result, expectedClientToken) {
		return errors.New("DirectAuth verification failed")
	}
	if err := msg.WriteMsg(conn, &models.JsonResponse{
		Code:   0,
		Msg:    "DirectAuthOk",
		Result: gwToken,
	}); err != nil {
		return fmt.Errorf("write DirectAuthOk: %w", err)
	}
	return conn.SetDeadline(time.Time{})
}

// directAuthAsDialer performs mutual DirectAuth on a KCP stream where the gateway is
// the KCP dialer: writes DirectAuthOk(gwToken) first (triggering AcceptKCP on the peer)
// and reads DirectAuth(clientToken).
func directAuthAsDialer(conn net.Conn, expectedClientToken, gwToken string) error {
	if err := conn.SetDeadline(time.Now().Add(p2pAuthTimeout)); err != nil {
		return err
	}
	if err := msg.WriteMsg(conn, &models.JsonResponse{
		Code:   0,
		Msg:    "DirectAuthOk",
		Result: gwToken,
	}); err != nil {
		return fmt.Errorf("write DirectAuthOk: %w", err)
	}
	rawMsg, err := msg.ReadMsg(conn)
	if err != nil {
		return fmt.Errorf("read DirectAuth: %w", err)
	}
	resp, ok := rawMsg.(*models.JsonResponse)
	if !ok || resp.Code != 0 || resp.Msg != "DirectAuth" || !constantTimeEqual(resp.Result, expectedClientToken) {
		return errors.New("DirectAuth verification failed")
	}
	return conn.SetDeadline(time.Time{})
}
