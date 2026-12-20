package gateway

import (
	"errors"
	"log"
	"net"
	"strconv"
	"time"

	"github.com/OpenIoTHub/utils/v2/models"
	"github.com/OpenIoTHub/utils/v2/msg"
	nettool "github.com/OpenIoTHub/utils/v2/net"
	"github.com/OpenIoTHub/utils/v2/net/p2p"
	"github.com/libp2p/go-yamux"
	"github.com/xtaci/kcp-go/v5"
)

// 作为客户端主动去连接内网client的方式创建穿透连接
func MakeP2PSessionAsClient(stream net.Conn, ctrlmMsg *models.ReqNewP2PCtrlAsClient, token *models.TokenClaims) (*yamux.Session, *net.UDPConn, error) {
	return MakeP2PSessionAsClientWithAuth(stream, ctrlmMsg, token, false)
}

func MakeP2PSessionAsClientWithAuth(stream net.Conn, ctrlmMsg *models.ReqNewP2PCtrlAsClient, token *models.TokenClaims, requireAuth bool) (*yamux.Session, *net.UDPConn, error) {
	if ctrlmMsg == nil {
		stream.Close()
		return nil, nil, errors.New("nil ReqNewP2PCtrlAsClient")
	}
	if ctrlmMsg.AuthToken == "" && requireAuth {
		stream.Close()
		return nil, nil, errors.New("p2p auth required")
	}

	externalUDPAddr, listener, err := p2p.GetP2PListener(token)
	if err != nil {
		log.Println(err.Error())
		stream.Close()
		if listener != nil {
			listener.Close()
		}
		return nil, nil, err
	}

	gwToken := ""
	if ctrlmMsg.AuthToken != "" {
		gwToken, err = generateAuthToken()
		if err != nil {
			listener.Close()
			stream.Close()
			return nil, nil, err
		}
		externalUDPAddr.Zone = AuthZonePrefix + gwToken
	}

	err = msg.WriteMsg(stream, externalUDPAddr)
	if err != nil {
		log.Println(err)
		listener.Close()
		stream.Close()
		return nil, nil, err
	}
	rawMsg, err := msg.ReadMsg(stream)
	stream.Close()
	if err != nil {
		log.Println(err)
		listener.Close()
		return nil, nil, err
	}
	switch rawMsg.(type) {
	case *models.OK:
		log.Printf("remote net info")
		remoteAddr := net.JoinHostPort(ctrlmMsg.ExternalIp, strconv.Itoa(ctrlmMsg.ExternalPort))
		kcpconn, err := kcp.NewConn(remoteAddr, nil, 10, 3, listener)
		if err != nil {
			log.Println(err.Error())
			listener.Close()
			if kcpconn != nil {
				kcpconn.Close()
			}
			return nil, nil, err
		}
		//设置
		nettool.SetYamuxConn(kcpconn)
		time.Sleep(time.Second)

		if ctrlmMsg.AuthToken != "" {
			if err := directAuthAsDialer(kcpconn, ctrlmMsg.AuthToken, gwToken); err != nil {
				kcpconn.Close()
				listener.Close()
				log.Println(err)
				return nil, nil, err
			}
			p2pSubSession, err := yamux.Server(kcpconn, yamux.DefaultConfig())
			if err != nil {
				kcpconn.Close()
				listener.Close()
				log.Println("create sub session err:" + err.Error())
				return nil, nil, err
			}
			return p2pSubSession, listener, nil
		}

		if err := kcpconn.SetDeadline(time.Now().Add(p2pAuthTimeout)); err != nil {
			kcpconn.Close()
			listener.Close()
			return nil, nil, err
		}
		err = msg.WriteMsg(kcpconn, &models.Ping{})
		if err != nil {
			listener.Close()
			kcpconn.Close()
			log.Println(err)
			return nil, nil, err
		}
		rawMsg, err := msg.ReadMsg(kcpconn)
		if err != nil {
			kcpconn.Close()
			listener.Close()
			log.Println(err)
			return nil, nil, err
		}
		switch rawMsg.(type) {
		case *models.Pong:
			log.Printf("get pong from p2p kcpconn")
			if err := kcpconn.SetDeadline(time.Time{}); err != nil {
				kcpconn.Close()
				listener.Close()
				return nil, nil, err
			}
			p2pSubSession, err := yamux.Server(kcpconn, yamux.DefaultConfig())
			if err != nil {
				if p2pSubSession != nil {
					p2pSubSession.Close()
				}
				listener.Close()
				kcpconn.Close()
				log.Println("create sub session err:" + err.Error())
				return nil, nil, err
			}
			return p2pSubSession, listener, nil
		default:
			listener.Close()
			kcpconn.Close()
			log.Printf("type err")
		}
	default:
		listener.Close()
		log.Printf("type err")
	}
	return nil, nil, errors.New("gateway p2pManagerAsClient 失败")
}
