package gnb

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/free-ran-ue/free-ran-ue/v2/logger"
)

func TestSessionDownlinkUsesOwnSocket(t *testing.T) {
	log := logger.NewGnbLogger("error", "", true)
	var tunnels sync.Map
	for i := 1; i <= 2; i++ {
		server, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := server.Close(); err != nil {
				t.Error(err)
			}
		}()
		client, err := net.DialUDP("udp", nil, server.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := client.Close(); err != nil {
				t.Error(err)
			}
		}()
		teid := []byte{0, 0, 0, byte(i)}
		session := &ranSession{id: int64(i + 3), dlTeid: teid, server: server, dataPlaneAddress: client.LocalAddr().(*net.UDPAddr)}
		tunnels.Store(hex.EncodeToString(teid), session)
		packet := []byte{0x32, 0xff, 0, 7, 0, 0, 0, byte(i), 0, 0, 0, 0, 0x45, byte(i), 0}
		forwardPacketToUe(packet, nil, &tunnels, &log)
		if err := client.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		buffer := make([]byte, 64)
		n, err := client.Read(buffer)
		if err != nil {
			t.Fatalf("session %d did not receive its downlink: %v", session.id, err)
		}
		if !bytes.Equal(buffer[:n], packet[12:]) {
			t.Fatalf("session %d received another payload: %x", session.id, buffer[:n])
		}
	}
}

func TestParseGtpPacket(t *testing.T) {
	for _, flags := range []byte{0x30, 0x32, 0x34} {
		header := []byte{flags, 0xff, 0, 0, 0, 0, 0, 42}
		if flags&7 != 0 {
			header = append(header, 0, 0, 0, 0)
		}
		if flags&4 != 0 {
			header[11] = 0x85
			header = append(header, 1, 0x10, 1, 0)
		}
		packet := append(header, 0x45, 0, 0, 20)
		binary.BigEndian.PutUint16(packet[2:4], uint16(len(packet)-8))
		teid, payload, err := parseGtpPacket(packet)
		if err != nil || teid != "0000002a" || !bytes.Equal(payload, []byte{0x45, 0, 0, 20}) {
			t.Fatalf("flags %x: teid=%s payload=%x err=%v", flags, teid, payload, err)
		}
		for n := 0; n < len(header); n++ {
			if _, _, err := parseGtpPacket(packet[:n]); err == nil {
				t.Fatalf("accepted truncated header of length %d", n)
			}
		}
	}
	for _, packet := range [][]byte{
		{0x34, 0xff, 0, 5, 0, 0, 0, 1, 0, 0, 0, 0x85, 0},
		{0x34, 0xff, 0, 5, 0, 0, 0, 1, 0, 0, 0, 0x85, 2},
		{0x30, 1, 0, 0, 0, 0, 0, 1},
	} {
		if _, _, err := parseGtpPacket(packet); err == nil {
			t.Fatalf("accepted malformed GTP: %x", packet)
		}
	}
}

func TestCancelledUplinkDoesNotWaitForGtpReader(t *testing.T) {
	log := logger.NewGnbLogger("error", "", true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		formatGtpPacketAndWriteToGtpChannel(ctx, []byte{0, 0, 0, 1}, []byte{0x45}, make(chan []byte), &log)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("uplink blocked after cancellation")
	}
}
