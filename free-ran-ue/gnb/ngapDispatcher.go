package gnb

import (
	"encoding/hex"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/free-ran-ue/free-ran-ue/v2/constant"
	"github.com/free5gc/ngap/ie"
	"github.com/free5gc/ngap/message"
)

type ngapDispatcher struct{}

func (d *ngapDispatcher) start(g *Gnb) {
	g.NgapLog.Infoln("NGAP dispatcher started")
	ngapBuffer := make([]byte, 1024)
	for {
		n, err := g.n2Conn.Read(ngapBuffer)
		if err != nil {
			if errors.Is(err, net.ErrClosed) || errors.Is(err, io.EOF) || strings.Contains(err.Error(), "bad file descriptor") {
				g.NgapLog.Debugln("NGAP connection closed")
				return
			}
			g.NgapLog.Errorf("Error reading NGAP buffer: %v", err)
			continue
		}
		g.NgapLog.Tracef("Received %d bytes of NGAP packet: %+v", n, ngapBuffer[:n])
		g.NgapLog.Debugln("Receive NGAP packet")

		tmp := make([]byte, n)
		copy(tmp, ngapBuffer[:n])
		d.dispatch(g, tmp)
	}
}

func (d *ngapDispatcher) dispatch(g *Gnb, ngapRaw []byte) {
	ngapMsg, err := message.Parse(ngapRaw)
	if err != nil {
		g.NgapLog.Errorf("Error decoding NGAP PDU: %v", err)
		return
	}

	switch msg := ngapMsg.(type) {
	case *message.DownlinkNASTransport:
		g.NgapLog.Debugln("Processing NGAP Downlink NAS Transport")
		d.downLinkNASTransportProcessor(g, msg)
	case *message.InitialContextSetupRequest:
		g.NgapLog.Debugln("Processing NGAP Initial Context Setup")
		d.initialContextSetupProcessor(g, msg)
	case *message.PDUSessionResourceSetupRequest:
		g.NgapLog.Debugln("Processing NGAP PDU Session Resource Setup")
		d.pduSessionResourceSetupProcessor(g, msg, ngapRaw)
	case *message.UEContextReleaseCommand:
		g.NgapLog.Debugln("Processing NGAP UE Context Release")
		d.ueContextReleaseProcessor(g, msg)
	case *message.PDUSessionResourceModifyConfirm:
		g.NgapLog.Debugln("Processing NGAP PDU Session Resource Modify Indication")
		d.pduSessionResourceModifyIndicationProcessor(g, msg, ngapRaw)
	default:
		g.NgapLog.Warnf("Unknown NGAP PDU message: %T", ngapMsg)
	}
}

func (d *ngapDispatcher) downLinkNASTransportProcessor(g *Gnb, msg *message.DownlinkNASTransport) {
	if msg.AMFUENGAPID == nil || msg.RANUENGAPID == nil || msg.NASPDU == nil {
		g.NgapLog.Errorf("Error downlink NAS transport: missing mandatory IE")
		return
	}

	amfUeNgapId := msg.AMFUENGAPID.Value
	ranUeNgapId := msg.RANUENGAPID.Value

	downLinkNASTransportMessage := make([]byte, len(msg.NASPDU.Value))
	copy(downLinkNASTransportMessage, msg.NASPDU.Value)
	g.NgapLog.Tracef("Get downlink NAS transport message: %+v", downLinkNASTransportMessage)

	ueValue, exist := g.ranUeConns.Load(ranUeNgapId)
	if !exist {
		g.NgapLog.Errorf("Error downlink NAS transport: Ran UE with ranUeNgapId %d not found", ranUeNgapId)
		return
	}
	ranUe := ueValue.(*RanUe)

	if ranUe.GetAmfUeId() == -1 {
		ranUe.SetAmfUeId(amfUeNgapId)
	}

	n, err := ranUe.GetN1Conn().Write(downLinkNASTransportMessage)
	if err != nil {
		g.NgapLog.Errorf("Error send downlink NAS transport message to UE: %v", err)
		return
	}
	g.NgapLog.Tracef("Sent %d bytes of downlink NAS transport message to UE", n)
	g.NgapLog.Debugf("Send downlink NAS transport message to UE %s", ranUe.GetMobileIdentityIMSI())
}

func (d *ngapDispatcher) initialContextSetupProcessor(g *Gnb, msg *message.InitialContextSetupRequest) {
	if msg.AMFUENGAPID == nil || msg.RANUENGAPID == nil || msg.NASPDU == nil {
		g.NgapLog.Errorf("Error initial context setup: missing mandatory IE")
		return
	}

	amfUeNgapId := msg.AMFUENGAPID.Value
	ranUeNgapId := msg.RANUENGAPID.Value

	nasPdu := make([]byte, len(msg.NASPDU.Value))
	copy(nasPdu, msg.NASPDU.Value)
	g.NgapLog.Tracef("Get initial context setup NASPDU: %+v", nasPdu)

	ueValue, exist := g.ranUeConns.Load(ranUeNgapId)
	if !exist {
		g.NgapLog.Errorf("Error initial context setup: Ran UE with ranUeNgapId %d not found", ranUeNgapId)
		return
	}
	ranUe := ueValue.(*RanUe)

	if ranUe.GetAmfUeId() != amfUeNgapId {
		g.NgapLog.Errorf("Error initial context setup: Ran UE with ranUeNgapId %d has amfUeNgapId %d, expected %d", ranUeNgapId, ranUe.GetAmfUeId(), amfUeNgapId)
		return
	}

	initialContextSetupResponse, err := getNgapInitialContextSetupResponse(amfUeNgapId, ranUeNgapId)
	if err != nil {
		g.NgapLog.Errorf("Error get initial context setup response: %v", err)
		return
	}
	g.NgapLog.Tracef("Get initial context setup response: %+v", initialContextSetupResponse)

	n, err := g.n2Conn.Write(initialContextSetupResponse)
	if err != nil {
		g.NgapLog.Errorf("Error send initial context setup response to AMF: %v", err)
		return
	}
	g.NgapLog.Tracef("Sent %d bytes of initial context setup response to AMF", n)
	g.NgapLog.Debugln("Send initial context setup response to AMF")

	n, err = ranUe.GetN1Conn().Write(nasPdu)
	if err != nil {
		g.NgapLog.Errorf("Error send initial context setup NASPDU to UE: %v", err)
		return
	}
	g.NgapLog.Tracef("Sent %d bytes of initial context setup NASPDU to UE", n)
	g.NgapLog.Debugln("Send initial context setup NASPDU to UE %s", ranUe.GetMobileIdentityIMSI())
}

func (d *ngapDispatcher) pduSessionResourceSetupProcessor(g *Gnb, msg *message.PDUSessionResourceSetupRequest, ngapRaw []byte) {
	if msg.AMFUENGAPID == nil || msg.RANUENGAPID == nil || msg.PDUSessionResourceSetupListSUReq == nil {
		g.NgapLog.Errorln("PDU session setup missing mandatory IE")
		return
	}
	value, ok := g.ranUeConns.Load(msg.RANUENGAPID.Value)
	if !ok {
		g.NgapLog.Errorln("PDU session setup for unknown UE")
		return
	}
	ranUe := value.(*RanUe)
	if ranUe.GetAmfUeId() != msg.AMFUENGAPID.Value {
		g.NgapLog.Errorln("PDU session setup AMF UE ID mismatch")
		return
	}
	for _, item := range msg.PDUSessionResourceSetupListSUReq.List {
		if item.PDUSessionID == nil || item.PDUSessionResourceSetupRequestTransfer == nil || item.PDUSessionNASPDU == nil {
			g.NgapLog.Errorln("PDU session setup item missing mandatory IE")
			return
		}
		id := item.PDUSessionID.Value
		if id != constant.PDU_SESSION_ID && id != constant.PDU_SESSION_ID2 {
			g.NgapLog.Errorf("Unsupported PDU session %d", id)
			return
		}
		if _, exists := ranUe.sessions.Load(id); exists {
			g.NgapLog.Errorf("Duplicate PDU session %d", id)
			return
		}
		var request ie.PDUSessionResourceSetupRequestTransfer
		if err := ie.UnmarshalBinary(*item.PDUSessionResourceSetupRequestTransfer, &request); err != nil {
			g.NgapLog.Errorln(err)
			return
		}
		var ulTeid []byte
		if request.ProtocolIEs != nil {
			for _, field := range request.ProtocolIEs.List {
				if field.ULNGUUPTNLInformation != nil {
					if tunnel, ok := field.ULNGUUPTNLInformation.Choice.(*ie.GTPTunnel); ok && tunnel.GTPTEID != nil {
						ulTeid = tunnel.GTPTEID.Value
					}
				}
			}
		}
		if len(ulTeid) != 4 {
			g.NgapLog.Errorln("PDU session has no valid uplink TEID")
			return
		}
		session := &ranSession{id: id, ulTeid: ulTeid, dlTeid: g.teidGenerator.AllocateTeid()}
		if len(session.dlTeid) != 4 {
			g.NgapLog.Errorln("No downlink TEID available")
			return
		}
		transfer := buildPduSessionResourceSetupResponseTransfer(session.dlTeid, g.ranN3Ip, 1, false, ie.QosFlowPerTNLInformationItem{})
		if ranUe.IsNrdcActivated() && id == constant.PDU_SESSION_ID2 {
			// Each session has one N3 endpoint; session 2 advertises the secondary's tunnel.
			forward := *msg
			forward.PDUSessionResourceSetupListSUReq = &ie.PDUSessionResourceSetupListSUReq{List: []ie.PDUSessionResourceSetupItemSUReq{item}}
			raw, err := forward.MarshalBinary()
			if err != nil {
				g.teidGenerator.ReleaseTeid(session.dlTeid)
				g.NgapLog.Errorln(err)
				return
			}
			secondary, err := g.xnPduSessionResourceSetupRequestTransfer(ranUe.GetMobileIdentityIMSI(), raw)
			if err != nil {
				g.teidGenerator.ReleaseTeid(session.dlTeid)
				g.XnLog.Errorln(err)
				return
			}
			if secondary.QosFlowPerTNLInformation == nil {
				g.teidGenerator.ReleaseTeid(session.dlTeid)
				g.XnLog.Errorln("Secondary returned no tunnel")
				return
			}
			transfer.DLQosFlowPerTNLInformation = secondary.QosFlowPerTNLInformation
		}
		ranUe.sessions.Store(id, session)
		if id == constant.PDU_SESSION_ID {
			ranUe.ranSession = session
		}
		g.dlTeidToUe.Store(hex.EncodeToString(session.dlTeid), session)
		g.imsiTodlTeidAndUeType.Store(sessionKey(ranUe.GetMobileIdentityIMSI(), id), dlTeidAndUeType{dlTeid: session.dlTeid, ueType: constant.UE_TYPE_RAN})
		encoded, err := ie.MarshalBinary(&transfer)
		if err != nil {
			g.NgapLog.Errorln(err)
			return
		}
		response, err := getPduSessionResourceSetupResponse(ranUe.GetAmfUeId(), ranUe.GetRanUeId(), id, encoded)
		if err != nil {
			g.NgapLog.Errorln(err)
			return
		}
		if _, err := g.n2Conn.Write(response); err != nil {
			g.NgapLog.Errorln(err)
			return
		}
		if _, err := ranUe.GetN1Conn().Write(item.PDUSessionNASPDU.Value); err != nil {
			g.NgapLog.Errorln(err)
			return
		}
		select {
		case ranUe.GetPduSessionEstablishmentCompleteChan() <- struct{}{}:
		case <-time.After(15 * time.Second):
			g.NgapLog.Errorln("PDU session waiter timed out")
		}
		g.NgapLog.Infof("UE %s PDU session %d established (UL %x, DL %x)", ranUe.GetMobileIdentityIMSI(), id, session.ulTeid, session.dlTeid)
	}
}

func (d *ngapDispatcher) ueContextReleaseProcessor(g *Gnb, msg *message.UEContextReleaseCommand) {
	if msg.UENGAPIDs == nil {
		g.NgapLog.Errorf("Error ue context release: missing mandatory IE")
		return
	}

	uePair, ok := msg.UENGAPIDs.Choice.(*ie.UENGAPIDPair)
	if !ok || uePair.AMFUENGAPID == nil || uePair.RANUENGAPID == nil {
		g.NgapLog.Errorf("Error ue context release: unexpected UENGAPIDs choice")
		return
	}
	amfUeNgapId, ranUeNgapId := uePair.AMFUENGAPID.Value, uePair.RANUENGAPID.Value

	ueValue, exist := g.ranUeConns.Load(ranUeNgapId)
	if !exist {
		g.NgapLog.Errorf("Error ue context release: Ran UE with ranUeNgapId %d not found", ranUeNgapId)
		return
	}
	ranUe := ueValue.(*RanUe)

	if ranUe.GetAmfUeId() != amfUeNgapId {
		g.NgapLog.Errorf("Error ue context release: Ran UE with ranUeNgapId %d has amfUeNgapId %d, expected %d", ranUeNgapId, ranUe.GetAmfUeId(), amfUeNgapId)
		return
	}

	ngapUeContextReleaseCompleteMessage, err := getNgapUeContextReleaseCompleteMessage(ranUe.GetAmfUeId(), ranUe.GetRanUeId(), ranUe.sessionIDs(), g.plmnId, g.tai, g.gnbId)
	if err != nil {
		g.NgapLog.Errorf("Error get ngap ue context release complete message: %v", err)
		return
	}
	g.NgapLog.Tracef("Get ngap ue context release complete message: %+v", ngapUeContextReleaseCompleteMessage)

	n, err := g.n2Conn.Write(ngapUeContextReleaseCompleteMessage)
	if err != nil {
		g.NgapLog.Errorf("Error send ngap ue context release complete message to AMF: %v", err)
		return
	}
	g.NgapLog.Tracef("Sent %d bytes of ngap ue context release complete message to AMF", n)
	g.NgapLog.Debugln("Send ngap ue context release complete message to AMF")

	ranUe.GetUeContextReleaseCompleteChan() <- struct{}{}
}

func (d *ngapDispatcher) pduSessionResourceModifyIndicationProcessor(g *Gnb, msg *message.PDUSessionResourceModifyConfirm, ngapRaw []byte) {
	if msg.AMFUENGAPID == nil || msg.RANUENGAPID == nil {
		g.NgapLog.Errorf("Error pdu session resource modify indication: missing mandatory IE")
		return
	}

	amfUeNgapId := msg.AMFUENGAPID.Value
	ranUeNgapId := msg.RANUENGAPID.Value

	if msg.PDUSessionResourceFailedToModifyListModCfm != nil {
		g.NgapLog.Errorf("ran ue with ranUeNgapId %d pdu session resource modify indication failed", ranUeNgapId)
		return
	}
	if msg.PDUSessionResourceModifyListModCfm != nil {
		g.NgapLog.Infof("ran ue with ranUeNgapId %d pdu session resource modify indication successful", ranUeNgapId)
	}

	ueValue, exist := g.ranUeConns.Load(ranUeNgapId)
	if !exist {
		g.NgapLog.Errorf("Error pdu session resource modify indication: Ran UE with ranUeNgapId %d not found", ranUeNgapId)
		return
	}
	ranUe := ueValue.(*RanUe)

	if ranUe.GetAmfUeId() != amfUeNgapId {
		g.NgapLog.Errorf("Error pdu session resource modify indication: Ran UE with ranUeNgapId %d has amfUeNgapId %d, expected %d", ranUeNgapId, ranUe.GetAmfUeId(), amfUeNgapId)
		return
	}

	// send confirm to Xm for update xnUE ULTEID
	if !ranUe.IsNrdcActivated() {
		if _, err := g.xnPduSessionResourceModifyConfirm(ranUe.GetMobileIdentityIMSI(), ngapRaw); err != nil {
			g.XnLog.Errorf("Error xn pdu session resource modify confirm: %v", err)
			return
		}
		g.XnLog.Debugln("XN PDU Session Resource Modify Confirm sent")
	}

	// send modify message to UE
	modifyMessage := []byte(constant.UE_TUNNEL_UPDATE)

	n, err := ranUe.GetN1Conn().Write(modifyMessage)
	if err != nil {
		g.NgapLog.Errorf("Error send modify message to UE: %v", err)
		return
	}
	g.NgapLog.Tracef("Sent %d bytes of modify message to UE", n)
	g.NgapLog.Debugln("Send Modify Message to UE")

	// update ranUe NRDC status
	if ranUe.IsNrdcActivated() {
		ranUe.DeactivateNrdc()
		g.NgapLog.Infof("UE %s NRDC deactivated", ranUe.GetMobileIdentityIMSI())
	} else {
		ranUe.ActivateNrdc()
		g.NgapLog.Infof("UE %s NRDC activated", ranUe.GetMobileIdentityIMSI())
	}

	ranUe.GetPduSessionModifyIndicationCompleteChan() <- struct{}{}
}
