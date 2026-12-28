package main

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.bug.st/serial"
)

type Config struct {
	Protocol string `json:"protocol"`
	Link     string `json:"link"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Serial   string `json:"serial"`
	Baud     int    `json:"baud"`
	DataBits int    `json:"dataBits"`
	Parity   string `json:"parity"`
	StopBits int    `json:"stopBits"`
	Units    []int  `json:"units"`
}
type LogEntry struct {
	Time string `json:"time"`
	Peer string `json:"peer"`
	RX   string `json:"rx"`
	TX   string `json:"tx"`
	Note string `json:"note"`
}
type Session struct {
	cfg         Config
	cancel      context.CancelFunc
	closer      io.Closer
	wg          sync.WaitGroup
	clientsMu   sync.Mutex
	clients     map[net.Conn]bool
	online      atomic.Int64
	rx, tx, err atomic.Uint64
	logsMu      sync.Mutex
	logs        []LogEntry
	endpoint    string
	stopped     atomic.Bool
}

func (s *Session) log(peer string, rx, tx []byte, note string) {
	s.logsMu.Lock()
	defer s.logsMu.Unlock()
	h := func(b []byte) string { return strings.ToUpper(hex.EncodeToString(b)) }
	l := LogEntry{time.Now().Format("15:04:05.000"), peer, h(rx), h(tx), note}
	if len(s.logs) >= 300 {
		copy(s.logs, s.logs[len(s.logs)-299:])
		s.logs = s.logs[:299]
	}
	s.logs = append(s.logs, l)
}
func (s *Session) handle(st *Store, peer string, b []byte) []byte {
	s.rx.Add(1)
	f, e := decode(s.cfg.Protocol, b)
	if e != nil {
		s.err.Add(1)
		s.log(peer, b, nil, e.Error())
		return nil
	}
	serialMode := s.cfg.Protocol != "TCP"
	if serialMode && f.Unit > 247 {
		s.err.Add(1)
		s.log(peer, b, nil, "RTU/ASCII 从站号超出范围")
		return nil
	}
	broadcast := serialMode && f.Unit == 0
	p := st.process(f.Unit, f.PDU, broadcast)
	if len(p) == 0 {
		note := "非本从站 / 不响应"
		if broadcast {
			note = "广播，无响应"
		}
		s.log(peer, b, nil, note)
		return nil
	}
	f.PDU = p
	q := encode(s.cfg.Protocol, f)
	if p[0]&0x80 != 0 {
		s.err.Add(1)
	}
	s.tx.Add(1)
	s.log(peer, b, q, fmt.Sprintf("站号 %d · FC %02X", f.Unit, p[0]))
	return q
}
func startSession(st *Store, c Config) (*Session, error) {
	if c.Protocol != "TCP" && c.Protocol != "RTU" && c.Protocol != "ASCII" {
		return nil, fmt.Errorf("无效协议")
	}
	if len(c.Units) == 0 || len(c.Units) > 32 {
		return nil, fmt.Errorf("需配置 1–32 个从站")
	}
	seen := map[int]bool{}
	for _, i := range c.Units {
		if seen[i] || i < 0 || i > 255 || (c.Protocol != "TCP" && (i < 1 || i > 247)) {
			return nil, fmt.Errorf("站号重复或超范围（RTU/ASCII 1–247，MBAP 0–255）")
		}
		seen[i] = true
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{cfg: c, cancel: cancel, clients: map[net.Conn]bool{}}
	fail := func(e error) (*Session, error) { cancel(); return nil, e }
	switch c.Link {
	case "TCP", "UDP":
		if c.Host == "" || c.Port < 0 || c.Port > 65535 || net.ParseIP(c.Host) == nil {
			return fail(fmt.Errorf("请输入有效监听 IP 与端口"))
		}
		a := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
		if c.Link == "TCP" {
			l, e := net.Listen("tcp", a)
			if e != nil {
				return fail(e)
			}
			s.closer = l
			s.endpoint = l.Addr().String()
			if e = st.configure(c.Units); e != nil {
				l.Close()
				return fail(e)
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				for {
					conn, e := l.Accept()
					if e != nil {
						if ctx.Err() == nil {
							s.log("TCP", nil, nil, e.Error())
						}
						return
					}
					s.clientsMu.Lock()
					if ctx.Err() != nil || len(s.clients) >= 64 {
						s.clientsMu.Unlock()
						conn.Close()
						continue
					}
					s.clients[conn] = true
					s.online.Add(1)
					s.wg.Add(1)
					s.clientsMu.Unlock()
					go func() {
						defer s.wg.Done()
						defer func() {
							conn.Close()
							s.clientsMu.Lock()
							delete(s.clients, conn)
							s.clientsMu.Unlock()
							s.online.Add(-1)
						}()
						fr := Framer{Mode: c.Protocol}
						buf := make([]byte, 4096)
						peer := conn.RemoteAddr().String()
						for ctx.Err() == nil {
							deadline := 500 * time.Millisecond
							if c.Protocol == "RTU" {
								deadline = 100 * time.Millisecond
							}
							_ = conn.SetReadDeadline(time.Now().Add(deadline))
							n, e := conn.Read(buf)
							idle := false
							if ne, ok := e.(net.Error); ok && ne.Timeout() {
								idle = true
								e = nil
							}
							for _, b := range fr.feed(buf[:n], idle) {
								if q := s.handle(st, peer, b); len(q) > 0 {
									_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
									if _, we := conn.Write(q); we != nil {
										return
									}
								}
							}
							if e != nil {
								return
							}
						}
					}()
				}
			}()
		} else {
			l, e := net.ListenPacket("udp", a)
			if e != nil {
				return fail(e)
			}
			s.closer = l
			s.endpoint = l.LocalAddr().String()
			if e = st.configure(c.Units); e != nil {
				l.Close()
				return fail(e)
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				b := make([]byte, 2048)
				for ctx.Err() == nil {
					n, peer, e := l.ReadFrom(b)
					if e != nil {
						return
					}
					q := s.handle(st, peer.String(), b[:n])
					if len(q) > 0 {
						_, _ = l.WriteTo(q, peer)
					}
				}
			}()
		}
	case "Serial":
		if strings.TrimSpace(c.Serial) == "" || c.Baud < 50 || c.Baud > 4000000 || c.DataBits < 5 || c.DataBits > 8 {
			return fail(fmt.Errorf("串口参数无效"))
		}
		mode := &serial.Mode{BaudRate: c.Baud, DataBits: c.DataBits}
		switch c.Parity {
		case "None":
			mode.Parity = serial.NoParity
		case "Even":
			mode.Parity = serial.EvenParity
		case "Odd":
			mode.Parity = serial.OddParity
		default:
			return fail(fmt.Errorf("校验位无效"))
		}
		switch c.StopBits {
		case 1:
			mode.StopBits = serial.OneStopBit
		case 2:
			mode.StopBits = serial.TwoStopBits
		default:
			return fail(fmt.Errorf("停止位无效"))
		}
		p, e := serial.Open(c.Serial, mode)
		if e != nil {
			return fail(e)
		}
		s.closer = p
		s.endpoint = c.Serial
		// 50 ms read timeout also flushes malformed/unknown RTU requests at idle.
		if e = p.SetReadTimeout(50 * time.Millisecond); e != nil {
			p.Close()
			return fail(e)
		}
		if e = st.configure(c.Units); e != nil {
			p.Close()
			return fail(e)
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			f := Framer{Mode: c.Protocol}
			buf := make([]byte, 512)
			for ctx.Err() == nil {
				n, e := p.Read(buf)
				if e != nil {
					if ctx.Err() == nil {
						s.log(c.Serial, nil, nil, e.Error())
						s.stopped.Store(true)
					}
					return
				}
				for _, b := range f.feed(buf[:n], n == 0) {
					if q := s.handle(st, c.Serial, b); len(q) > 0 {
						for len(q) > 0 {
							n, e := p.Write(q)
							if e != nil || n == 0 {
								s.log(c.Serial, nil, nil, "串口发送失败")
								s.stopped.Store(true)
								return
							}
							q = q[n:]
						}
					}
				}
			}
		}()
	default:
		return fail(fmt.Errorf("无效链路"))
	}
	return s, nil
}
func (s *Session) stop() {
	s.cancel()
	s.closer.Close()
	s.clientsMu.Lock()
	for c := range s.clients {
		c.Close()
	}
	s.clientsMu.Unlock()
	s.wg.Wait()
	s.stopped.Store(true)
}
