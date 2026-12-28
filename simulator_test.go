package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

func TestKnownVectors(t *testing.T) {
	raw, _ := hex.DecodeString("01030000000A")
	if crc(raw) != 0xCDC5 {
		t.Fatalf("CRC got %04X", crc(raw))
	}
	if lrc(raw) != 0xf2 {
		t.Fatalf("LRC %02X", lrc(raw))
	}
	a := encode("ASCII", Frame{Unit: 1, PDU: raw[1:]})
	if string(a) != ":01030000000AF2\r\n" {
		t.Fatal(string(a))
	}
}
func TestFraming(t *testing.T) {
	for _, m := range []string{"TCP", "RTU", "ASCII"} {
		t.Run(m, func(t *testing.T) {
			p := []byte{3, 255, 255, 0, 1}
			f := Frame{1, 0x1234, p}
			b := encode(m, f)
			d, e := decode(m, b)
			if e != nil || d.Unit != 1 || !bytes.Equal(d.PDU, p) {
				t.Fatal(d, e)
			}
			if m == "TCP" && d.Tx != f.Tx {
				t.Fatal(d)
			}
			fr := Framer{Mode: m}
			if len(fr.feed(b[:3], false)) != 0 {
				t.Fatal("fragment")
			}
			v := fr.feed(append(bytes.Clone(b[3:]), b...), false)
			if len(v) != 2 || !bytes.Equal(v[0], b) || !bytes.Equal(v[1], b) {
				t.Fatal(v)
			}
			bad := bytes.Clone(b)
			if m == "TCP" {
				bad[3] = 1
			} else if m == "ASCII" {
				bad[2] = 'Z'
			} else {
				bad[2] ^= 1
			}
			if _, err := decode(m, bad); err == nil {
				t.Fatal("bad accepted")
			}
		})
	}
}
func TestFunctions(t *testing.T) {
	b := &Bank{}
	cases := []struct{ req, want []byte }{
		{[]byte{6, 255, 255, 0x12, 0x34}, []byte{6, 255, 255, 0x12, 0x34}},
		{[]byte{3, 255, 255, 0, 1}, []byte{3, 2, 0x12, 0x34}},
		{[]byte{3, 255, 255, 0, 2}, []byte{0x83, 2}},
		{[]byte{3, 0, 0, 0, 126}, []byte{0x83, 3}},
		{[]byte{5, 255, 255, 255, 0}, []byte{5, 255, 255, 255, 0}},
		{[]byte{1, 255, 255, 0, 1}, []byte{1, 1, 1}},
		{[]byte{2, 255, 255, 0, 1}, []byte{2, 1, 0}},
		{[]byte{4, 255, 255, 0, 1}, []byte{4, 2, 0, 0}},
		{[]byte{15, 0, 0, 0, 10, 2, 0x81, 2}, []byte{15, 0, 0, 0, 10}},
		{[]byte{1, 0, 0, 0, 10}, []byte{1, 2, 0x81, 2}},
		{[]byte{16, 0, 0, 0, 2, 4, 0x11, 0x22, 0x33, 0x44}, []byte{16, 0, 0, 0, 2}},
		{[]byte{3, 0, 0, 0, 2}, []byte{3, 4, 0x11, 0x22, 0x33, 0x44}},
		{[]byte{22, 0, 0, 0xff, 0, 0, 0x55}, []byte{22, 0, 0, 0xff, 0, 0, 0x55}},
		{[]byte{3, 0, 0, 0, 1}, []byte{3, 2, 0x11, 0x55}},
		{[]byte{23, 0, 0, 0, 2, 0, 1, 0, 1, 2, 0xab, 0xcd}, []byte{23, 4, 0x11, 0x55, 0xab, 0xcd}},
		{[]byte{8, 0, 0, 0xaa, 0xbb}, []byte{8, 0, 0, 0xaa, 0xbb}},
		{[]byte{99}, []byte{0xe3, 1}},
		{[]byte{16, 255, 255, 0, 2, 4, 1, 2, 3, 4}, []byte{0x90, 2}},
		{[]byte{5, 0, 0, 0, 1}, []byte{0x85, 3}},
		{[]byte{15, 0, 0, 0, 8, 1}, []byte{0x8f, 3}},
	}
	for i, c := range cases {
		if got := execute(b, c.req); !bytes.Equal(got, c.want) {
			t.Errorf("%d got %X want %X", i, got, c.want)
		}
	}
}
func TestFullAddressAndLimits(t *testing.T) {
	b := &Bank{}
	for _, fc := range []byte{1, 2, 3, 4} {
		limit := 2000
		if fc >= 3 {
			limit = 125
		}
		for _, addr := range []int{0, 65536 - limit} {
			p := []byte{fc}
			p = add16(p, uint16(addr))
			p = add16(p, uint16(limit))
			r := execute(b, p)
			if r[0] != fc {
				t.Fatal(r)
			}
		}
	}
}
func TestByteOrders(t *testing.T) {
	expect := map[string][]uint16{"ABCD": {0x1122, 0x3344}, "BADC": {0x2211, 0x4433}, "CDAB": {0x3344, 0x1122}, "DCBA": {0x4433, 0x2211}}
	s := newStore()
	for o, w := range expect {
		q := ValueRequest{Unit: 1, Area: "holding", Address: 65534, Type: "uint32", Order: o, Value: "287454020"}
		got, e := s.value(q, true)
		if e != nil || got.Value != q.Value || len(got.Raw) != 2 || got.Raw[0] != w[0] || got.Raw[1] != w[1] {
			t.Fatal(o, got, e)
		}
		for _, c := range []struct{ typ, v string }{{"int64", "-9223372036854775808"}, {"uint64", "18446744073709551615"}, {"float64", "3.141592653589793"}, {"float32", "1.25"}, {"int16", "-32768"}} {
			q.Type = c.typ
			q.Address = 2
			q.Value = c.v
			g, e := s.value(q, true)
			if e != nil || g.Value != c.v {
				t.Fatal(o, c, g, e)
			}
		}
	}
	q := ValueRequest{Unit: 1, Area: "input", Address: 65534, Type: "string", Length: 2, Value: "中"}
	g, e := s.value(q, true)
	if e != nil || g.Value != "中" {
		t.Fatal(g, e)
	}
	q.Address = 65535
	if _, e = s.value(q, true); e == nil {
		t.Fatal("overrun")
	}
}
func TestMultiUnitBroadcastSnapshot(t *testing.T) {
	s := newStore()
	if e := s.configure([]int{1, 247}); e != nil {
		t.Fatal(e)
	}
	p := []byte{6, 255, 255, 0xaa, 0xbb}
	if s.process(0, p, true) != nil {
		t.Fatal("broadcast response")
	}
	for _, id := range []byte{1, 247} {
		if r := s.process(id, []byte{3, 255, 255, 0, 1}, false); !bytes.Equal(r, []byte{3, 2, 0xaa, 0xbb}) {
			t.Fatal(r)
		}
	}
	if s.process(2, p, false) != nil {
		t.Fatal("other unit responded")
	}
	s2 := newStore()
	if e := s2.restore(s.snapshot()); e != nil {
		t.Fatal(e)
	}
	if r := s2.process(247, []byte{3, 255, 255, 0, 1}, false); !bytes.Equal(r, []byte{3, 2, 0xaa, 0xbb}) {
		t.Fatal(r)
	}
}
func TestNetworkMatrix(t *testing.T) {
	for _, mode := range []string{"TCP", "RTU", "ASCII"} {
		for _, link := range []string{"TCP", "UDP"} {
			t.Run(mode+"_"+link, func(t *testing.T) {
				s := newStore()
				c := defaultConfig()
				c.Protocol = mode
				c.Link = link
				c.Port = 0
				sess, e := startSession(s, c)
				if e != nil {
					t.Fatal(e)
				}
				defer sess.stop()
				conn, e := net.DialTimeout(map[string]string{"TCP": "tcp", "UDP": "udp"}[link], sess.endpoint, 2*time.Second)
				if e != nil {
					t.Fatal(e)
				}
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
				exchange := func(pdu []byte, expected []byte, tx uint16) {
					t.Helper()
					b := encode(mode, Frame{1, tx, pdu})
					if link == "TCP" {
						if _, e := conn.Write(b[:2]); e != nil {
							t.Fatal(e)
						}
						time.Sleep(3 * time.Millisecond)
						if _, e := conn.Write(b[2:]); e != nil {
							t.Fatal(e)
						}
					} else {
						if _, e := conn.Write(b); e != nil {
							t.Fatal(e)
						}
					}
					want := encode(mode, Frame{1, tx, expected})
					got := make([]byte, len(want))
					if link == "TCP" {
						_, e = io.ReadFull(conn, got)
					} else {
						_, e = conn.Read(got)
					}
					if e != nil || !bytes.Equal(got, want) {
						t.Fatalf("got %x want %x err %v", got, want, e)
					}
				}
				exchange([]byte{6, 255, 255, 0x12, 0x34}, []byte{6, 255, 255, 0x12, 0x34}, 4)
				exchange([]byte{3, 255, 255, 0, 1}, []byte{3, 2, 0x12, 0x34}, 5)
				exchange([]byte{3, 255, 255, 0, 2}, []byte{0x83, 2}, 6)
				if sess.rx.Load() != 3 || sess.tx.Load() != 3 {
					t.Fatal("stats")
				}
			})
		}
	}
}
func TestInvalidFramesNoMutation(t *testing.T) {
	s := newStore()
	c := defaultConfig()
	c.Protocol = "RTU"
	se := &Session{cfg: c}
	b := encode("RTU", Frame{1, 0, []byte{6, 0, 1, 0xff, 0xff}})
	b[len(b)-1] ^= 1
	if se.handle(s, "test", b) != nil {
		t.Fatal("invalid crc response")
	}
	if s.units[1].Holding[1] != 0 {
		t.Fatal("write on corrupt frame")
	}
}
func TestRawStandardMBAP(t *testing.T) {
	b, _ := hex.DecodeString("1234000000060103ffff0001")
	f, e := decode("TCP", b)
	if e != nil || f.Tx != 0x1234 || binary.BigEndian.Uint16(f.PDU[1:]) != 65535 {
		t.Fatal(f, e)
	}
	if fmt.Sprintf("%x", encode("TCP", f)) != "1234000000060103ffff0001" {
		t.Fatal("wrong MBAP")
	}
}
