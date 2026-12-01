package ue

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/free-ran-ue/free-ran-ue/v2/constant"
	"github.com/free-ran-ue/util"
	"github.com/songgao/water"
)

type ueSession struct {
	id uint8
	pduSessionEstablishmentAccept
	ranIp, localIp, tunnelName string
	ranPort                    int
	mu                         sync.RWMutex
	conn                       net.Conn
	tun                        *water.Interface
}

func (u *Ue) newSessions() ([]*ueSession, error) {
	sessions := []*ueSession{{id: constant.PDU_SESSION_ID, ranIp: u.ranDataPlaneIp, ranPort: u.ranDataPlanePort, localIp: u.localDataPlaneIp, tunnelName: u.ueTunnelDeviceName}}
	if u.ranDataPlanePort2 == 0 && !u.isNrdcEnabled() {
		return sessions, nil
	}
	second := &ueSession{id: constant.PDU_SESSION_ID2, ranIp: u.ranDataPlaneIp, ranPort: u.ranDataPlanePort2, localIp: u.localDataPlaneIp}
	prefix := strings.TrimRight(u.ueTunnelDeviceName, "0123456789")
	index := 0
	if prefix != u.ueTunnelDeviceName {
		var err error
		index, err = strconv.Atoi(strings.TrimPrefix(u.ueTunnelDeviceName, prefix))
		if err != nil {
			return nil, err
		}
	}
	second.tunnelName = fmt.Sprintf("%s%d", prefix, index+1)
	if u.isNrdcEnabled() {
		second.ranIp, second.ranPort = u.nrdc.dcRanDataPlane.ip, u.nrdc.dcRanDataPlane.port
		if u.nrdc.dcLocalDataPlaneIp != "" {
			second.localIp = u.nrdc.dcLocalDataPlaneIp
		}
	}
	if net.ParseIP(second.ranIp) == nil || second.ranPort < 1 || second.ranPort > 65535 {
		return nil, fmt.Errorf("invalid second session endpoint %s:%d", second.ranIp, second.ranPort)
	}
	if second.ranIp == sessions[0].ranIp && second.ranPort == sessions[0].ranPort {
		return nil, fmt.Errorf("two sessions require distinct RAN endpoints")
	}
	return append(sessions, second), nil
}

func (u *Ue) setupTunnelDevice(session *ueSession) error {
	if u.ignoreSetupTunnel {
		return nil
	}
	tun, err := bringUpUeTunnelDevice(session.tunnelName, session.ueIp)
	if err != nil {
		return err
	}
	session.tun = tun
	u.dataWg.Add(1)
	go func() {
		defer u.dataWg.Done()
		buffer := make([]byte, 65535)
		for {
			n, err := tun.Read(buffer)
			if err != nil {
				return
			}
			if n == 0 || buffer[0]>>4 != 4 {
				continue
			}
			session.mu.RLock()
			_, err = session.conn.Write(buffer[:n])
			session.mu.RUnlock()
			if err != nil && !errors.Is(err, net.ErrClosed) {
				u.RanLog.Warnf("Session %d uplink: %v", session.id, err)
			}
		}
	}()
	u.readSessionDownlink(session, session.conn)
	u.TunLog.Infof("PDU session %d: %s on %s", session.id, session.ueIp, session.tunnelName)
	return nil
}

func (u *Ue) readSessionDownlink(session *ueSession, conn net.Conn) {
	tun := session.tun
	u.dataWg.Add(1)
	go func() {
		defer u.dataWg.Done()
		buffer := make([]byte, 65535)
		for {
			n, err := conn.Read(buffer)
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				u.RanLog.Warnf("Session %d downlink: %v", session.id, err)
				continue
			}
			if _, err := tun.Write(buffer[:n]); err != nil {
				return
			}
		}
	}()
}

func (u *Ue) closeDataPlane() {
	u.rwLock.Lock()
	defer u.rwLock.Unlock()
	if u.stopping {
		return
	}
	u.stopping = true
	for _, session := range u.sessions {
		session.mu.Lock()
		if session.conn != nil {
			if err := session.conn.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				u.RanLog.Warnln(err)
			}
		}
		if session.tun != nil {
			if err := session.tun.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				u.TunLog.Warnln(err)
			}
			session.tun = nil
		}
		session.mu.Unlock()
	}
}

func (u *Ue) updateDataPlane() {
	u.rwLock.Lock()
	defer u.rwLock.Unlock()
	if u.stopping || len(u.sessions) == 0 {
		return
	}
	session := u.sessions[len(u.sessions)-1]
	ip, port, localIp := u.nrdc.dcRanDataPlane.ip, u.nrdc.dcRanDataPlane.port, u.localDataPlaneIp
	if u.nrdc.dcLocalDataPlaneIp != "" {
		localIp = u.nrdc.dcLocalDataPlaneIp
	}
	if u.nrdc.enable {
		ip, port, localIp = u.ranDataPlaneIp, u.ranDataPlanePort, u.localDataPlaneIp
		if len(u.sessions) > 1 {
			port = u.ranDataPlanePort2
		}
	}
	conn, err := util.UdpDialWithOptionalLocalAddress(ip, port, localIp)
	if err != nil {
		u.RanLog.Warnln(err)
		return
	}
	if _, err := fmt.Fprintf(conn, "%s %s%s %d", constant.UE_DATA_PLANE_INITIAL_PACKET, constant.UE_IMSI_PREFIX, u.supi, session.id); err != nil {
		u.RanLog.Warnln(err)
		if closeErr := conn.Close(); closeErr != nil {
			u.RanLog.Warnln(closeErr)
		}
		return
	}
	session.mu.Lock()
	old := session.conn
	session.conn = conn
	session.mu.Unlock()
	if err := old.Close(); err != nil {
		u.RanLog.Warnln(err)
	}
	if session.tun != nil {
		u.readSessionDownlink(session, conn)
	}
	u.nrdc.enable = !u.nrdc.enable
}
