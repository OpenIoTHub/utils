package gateway

import (
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/OpenIoTHub/utils/v2/models"
	"github.com/OpenIoTHub/utils/v2/msg"
	nettool "github.com/OpenIoTHub/utils/v2/net"
	"github.com/OpenIoTHub/utils/v2/net/p2p"
	"github.com/libp2p/go-yamux"
	"github.com/xtaci/kcp-go/v5"
)

func MakeP2PSessionAsServer(stream net.Conn, ctrlmMsg *models.ReqNewP2PCtrlAsServer, token *models.TokenClaims) (sess *yamux.Session, kcplis *kcp.Listener, err error) {
	return MakeP2PSessionAsServerWithAuth(stream, ctrlmMsg, token, false)
}

func MakeP2PSessionAsServerWithAuth(stream net.Conn, ctrlmMsg *models.ReqNewP2PCtrlAsServer, token *models.TokenClaims, requireAuth bool) (sess *yamux.Session, kcplis *kcp.Listener, err error) {
	if ctrlmMsg == nil {
		stream.Close()
		return nil, nil, errors.New("nil ReqNewP2PCtrlAsServer")
	}
	if ctrlmMsg.AuthToken == "" && requireAuth {
		stream.Close()
		return nil, nil, errors.New("p2p auth required")
	}

	//监听一个随机端口号，接受P2P方的连接
	externalUDPAddr, listener, err := p2p.GetP2PListener(token)
	if err != nil {
		stream.Close()
		if listener != nil {
			listener.Close()
		}
		log.Println(err)
		return nil, nil, err
	}
	p2p.SendPackToPeerByReqNewP2PCtrlAsServer(listener, ctrlmMsg)

	gwToken := ""
	if ctrlmMsg.AuthToken != "" {
		gwToken, err = generateAuthToken()
		if err != nil {
			stream.Close()
			listener.Close()
			return nil, nil, err
		}
		externalUDPAddr.Zone = AuthZonePrefix + gwToken
	}

	err = msg.WriteMsg(stream, externalUDPAddr)
	if err != nil {
		stream.Close()
		listener.Close()
		log.Println(err)
		return nil, nil, err
	}
	laddr := listener.LocalAddr().(*net.UDPAddr)
	stream.Close()
	listener.Close()
	time.Sleep(time.Second)
	//开始转kcp监听
	return kcpListenerWithAuth(laddr, ctrlmMsg.AuthToken, gwToken, requireAuth)
}

func kcpListener(laddr *net.UDPAddr) (sess *yamux.Session, kcplis *kcp.Listener, err error) {
	return kcpListenerWithAuth(laddr, "", "", false)
}

func kcpListenerWithAuth(laddr *net.UDPAddr, clientToken, gwToken string, requireAuth bool) (sess *yamux.Session, kcplis *kcp.Listener, err error) {
	kcplis, err = kcp.ListenWithOptions(laddr.String(), nil, 10, 3)
	if err != nil {
		fmt.Println(err.Error())
		if kcplis != nil {
			kcplis.Close()
		}
		return nil, nil, err
	}
	err = kcplis.SetDeadline(time.Now().Add(time.Second * 5))
	if err != nil {
		kcplis.Close()
		return nil, nil, err
	}
	//为了防范风险，只接受一个kcp请求
	log.Println("start p2p kcp accpet")
	kcpconn, err := kcplis.AcceptKCP()
	if err != nil {
		kcplis.Close()
		if kcpconn != nil {
			kcpconn.Close()
		}
		log.Println(err.Error())
		return nil, nil, err
	}
	//配置
	nettool.SetYamuxConn(kcpconn)

	log.Println("accpeted")
	log.Println(kcpconn.RemoteAddr())
	// 从conn中读取p2p另一方发来的认证消息，认证成功之后包装为mux服务端
	err = kcplis.SetDeadline(time.Time{})
	if err != nil {
		kcplis.Close()
		kcpconn.Close()
		return nil, nil, err
	}
	sess, err = kcpConnHdlWithAuth(kcpconn, clientToken, gwToken, requireAuth)
	if err != nil {
		kcplis.Close()
		kcpconn.Close()
		return nil, nil, err
	}
	return sess, kcplis, nil
}

func kcpConnHdl(kcpconn net.Conn) (session *yamux.Session, err error) {
	return kcpConnHdlWithAuth(kcpconn, "", "", false)
}

func kcpConnHdlWithAuth(kcpconn net.Conn, clientToken, gwToken string, requireAuth bool) (session *yamux.Session, err error) {
	if clientToken != "" {
		if err = directAuthAsListener(kcpconn, clientToken, gwToken); err != nil {
			kcpconn.Close()
			log.Println(err.Error())
			return nil, err
		}
		session, err = yamux.Server(kcpconn, yamux.DefaultConfig())
		if err != nil {
			kcpconn.Close()
			log.Println(err.Error())
			return nil, err
		}
		return session, nil
	}

	if requireAuth {
		kcpconn.Close()
		return nil, errors.New("p2p auth required")
	}

	if err = kcpconn.SetDeadline(time.Now().Add(p2pAuthTimeout)); err != nil {
		kcpconn.Close()
		return nil, err
	}
	rawMsg, err := msg.ReadMsg(kcpconn)
	if err != nil {
		kcpconn.Close()
		log.Println(err.Error())
		return nil, err
	}
	switch rawMsg.(type) {
	case *models.Ping:
		fmt.Printf("P2P握手ping")
		err = msg.WriteMsg(kcpconn, &models.Pong{})
		if err != nil {
			kcpconn.Close()
			log.Println(err.Error())
			return nil, err
		}
		if err = kcpconn.SetDeadline(time.Time{}); err != nil {
			kcpconn.Close()
			return nil, err
		}
		session, err = yamux.Server(kcpconn, yamux.DefaultConfig())
		if err != nil {
			kcpconn.Close()
			log.Println(err.Error())
			return nil, err
		}
		return session, nil
	default:
		log.Println("获取到了一个未知的P2P握手消息")
		kcpconn.Close()
		return nil, fmt.Errorf("获取到了一个未知的P2P握手消息")
	}
}
