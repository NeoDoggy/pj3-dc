package ue

import (
	"github.com/free-ran-ue/free-ran-ue/v2/logger"
	"github.com/free5gc/nas/ie"
	"github.com/free5gc/nas/message"
	"net"
	"testing"

	"github.com/free-ran-ue/free-ran-ue/v2/constant"
)

func TestSessionEndpoints(t *testing.T) {
	for _, dc := range []bool{false, true} {
		u := &Ue{ranDataPlaneIp: "10.0.2.3", ranDataPlanePort: 31414, ranDataPlanePort2: 31416, localDataPlaneIp: "10.0.2.2", ueTunnelDeviceName: "ueTun0", nrdc: nrdc{enable: dc, dcRanDataPlane: dcRanDataPlane{ip: "10.0.2.4", port: 31414}}}
		sessions, err := u.newSessions()
		if err != nil {
			t.Fatal(err)
		}
		first, second := sessions[0], sessions[1]
		if first.id != constant.PDU_SESSION_ID || second.id != constant.PDU_SESSION_ID2 || first.tunnelName != "ueTun0" || second.tunnelName != "ueTun1" {
			t.Fatalf("wrong session identities: %+v %+v", first, second)
		}
		if first.ranIp != "10.0.2.3" || first.ranPort != 31414 {
			t.Fatal("master session changed")
		}
		if dc {
			if second.ranIp != "10.0.2.4" || second.ranPort != 31414 {
				t.Fatal("DC session does not use secondary RAN")
			}
		} else if second.ranIp != first.ranIp || second.ranPort != 31416 {
			t.Fatal("single RAN session does not use second port")
		}
	}
}

func TestLegacySessionAndEndpointValidation(t *testing.T) {
	u := &Ue{ranDataPlaneIp: "127.0.0.1", ranDataPlanePort: 31414, ueTunnelDeviceName: "ueTun12"}
	sessions, err := u.newSessions()
	if err != nil || len(sessions) != 1 {
		t.Fatalf("legacy config: %v", err)
	}
	u.ranDataPlanePort2 = 31414
	if _, err := u.newSessions(); err == nil {
		t.Fatal("accepted colliding session endpoints")
	}
	u.ranDataPlanePort2 = 65536
	if _, err := u.newSessions(); err == nil {
		t.Fatal("accepted out-of-range UDP port")
	}
	u.ranDataPlanePort2 = 31416
	sessions, err = u.newSessions()
	if err != nil || sessions[1].tunnelName != "ueTun13" {
		t.Fatalf("second UE tunnel naming: %v", err)
	}
}

func TestAcceptKeepsSessionAddressesSeparate(t *testing.T) {
	log := logger.NewUeLogger("error", "", true)
	u := &Ue{UeLogger: &log}
	first, second := &ueSession{id: 4}, &ueSession{id: 5}
	for index, session := range []*ueSession{first, second} {
		accept := &message.PDUSessEstAccept{
			PDUSessId: session.id, PTI: 1,
			SelectedPDUSessType: &ie.PDUSessType{Value: ie.PDUSessType_IPv4},
			SelectedSSCMode:     &ie.SSCMode{Mode: ie.SSCMODE1},
			AuthoQosRules:       &ie.QosRules{Rules: []ie.QosRule{{RuleId: 1, OpCode: ie.OpCode_CreateNewQosRule, IsDefaultDQR: true, QFI: 1}}},
			SessAMBR:            &ie.SessAMBR{}, PDUAddr: &ie.PDUAddr{IPv4: []byte{10, 60, 0, byte(index + 1)}},
		}
		raw, err := accept.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		transport := &message.DLNASTransport{PayloadCntr: &ie.PayloadCntr{Contents: raw}}
		if err := u.extractUeInformationFromNasPduSessionEstablishmentAccept(session, transport); err != nil {
			t.Fatal(err)
		}
		if err := u.extractUeInformationFromNasPduSessionEstablishmentAccept(&ueSession{id: 6}, transport); err == nil {
			t.Fatal("accepted another session's NAS address")
		}
	}
	if net.ParseIP(first.ueIp).Equal(net.ParseIP(second.ueIp)) || first.ueIp != "10.60.0.1" || second.ueIp != "10.60.0.2" {
		t.Fatalf("session state overwritten: %s, %s", first.ueIp, second.ueIp)
	}
}
