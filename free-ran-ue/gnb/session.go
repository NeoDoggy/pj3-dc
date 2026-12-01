package gnb

import (
	"fmt"
	"net"
	"sync"
)

type ranSession struct {
	id               int64
	ulTeid, dlTeid   []byte
	mu               sync.RWMutex
	dataPlaneAddress *net.UDPAddr
	server           *net.UDPConn
}

func sessionKey(imsi string, id int64) string { return fmt.Sprintf("%s %d", imsi, id) }

func (s *ranSession) GetUlTeid() []byte     { return s.ulTeid }
func (s *ranSession) GetDlTeid() []byte     { return s.dlTeid }
func (s *ranSession) SetUlTeid(teid []byte) { s.ulTeid = teid }
func (s *ranSession) SetDlTeid(teid []byte) { s.dlTeid = teid }

func (s *ranSession) GetDataPlaneAddress() *net.UDPAddr {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dataPlaneAddress
}

func (s *ranSession) SetDataPlaneAddress(address *net.UDPAddr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dataPlaneAddress = address
}
