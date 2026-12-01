package gnb

import (
	"net"

	"github.com/free-ran-ue/free-ran-ue/v2/constant"
)

type XnUe struct {
	imsi string

	*ranSession
}

func NewXnUe(imsi string, dlTeid []byte, dataPlaneAddress *net.UDPAddr) *XnUe {
	return &XnUe{
		imsi: imsi,

		ranSession: &ranSession{id: constant.PDU_SESSION_ID, dlTeid: dlTeid, dataPlaneAddress: dataPlaneAddress},
	}
}

func (x *XnUe) Release(teidGenerator *TeidGenerator) {
	teidGenerator.ReleaseTeid(x.dlTeid)
}

func (x *XnUe) GetIMSI() string {
	return x.imsi
}
