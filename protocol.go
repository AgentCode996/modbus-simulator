package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sync"
)

const maxAddress = 65536

type Bank struct {
	Coil, Discrete [maxAddress]bool
	Holding, Input [maxAddress]uint16
}
type Store struct {
	mu    sync.RWMutex
	units map[byte]*Bank
}

func newStore() *Store              { return &Store{units: map[byte]*Bank{1: &Bank{}}} }
func (s *Store) unit(id byte) *Bank { return s.units[id] }
func (s *Store) configure(ids []int) error {
	if len(ids) < 1 || len(ids) > 32 {
		return fmt.Errorf("从站数量必须为 1–32")
	}
	next := map[byte]*Bank{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, i := range ids {
		if i < 0 || i > 255 {
			return fmt.Errorf("从站编号范围 0–255")
		}
		if _, ok := next[byte(i)]; ok {
			return fmt.Errorf("从站编号重复")
		}
		b := s.units[byte(i)]
		if b == nil {
			b = &Bank{}
		}
		next[byte(i)] = b
	}
	s.units = next
	return nil
}
func u16(b []byte) uint16             { return binary.BigEndian.Uint16(b) }
func add16(b []byte, i uint16) []byte { return binary.BigEndian.AppendUint16(b, i) }
func validRange(a, n int) bool        { return a >= 0 && a < maxAddress && n > 0 && n <= maxAddress-a }
func except(fc, code byte) []byte     { return []byte{fc | 0x80, code} }
func (s *Store) process(id byte, p []byte, broadcast bool) []byte {
	if len(p) == 0 || len(p) > 253 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if broadcast {
		switch p[0] {
		case 5, 6, 15, 16, 22:
			for _, b := range s.units {
				_ = execute(b, p)
			}
		}
		return nil
	}
	b := s.unit(id)
	if b == nil {
		return nil
	}
	return execute(b, p)
}
func execute(b *Bank, p []byte) []byte {
	fc := p[0]
	bad := func() []byte { return except(fc, 3) }
	addrbad := func() []byte { return except(fc, 2) }
	switch fc {
	case 1, 2, 3, 4:
		if len(p) != 5 {
			return bad()
		}
		a, n := int(u16(p[1:])), int(u16(p[3:]))
		limit := 125
		if fc <= 2 {
			limit = 2000
		}
		if n < 1 || n > limit {
			return bad()
		}
		if !validRange(a, n) {
			return addrbad()
		}
		if fc <= 2 {
			q := make([]byte, 2+(n+7)/8)
			q[0] = fc
			q[1] = byte(len(q) - 2)
			bits := &b.Coil
			if fc == 2 {
				bits = &b.Discrete
			}
			for i := 0; i < n; i++ {
				if bits[a+i] {
					q[2+i/8] |= 1 << uint(i%8)
				}
			}
			return q
		}
		regs := &b.Holding
		if fc == 4 {
			regs = &b.Input
		}
		q := []byte{fc, byte(n * 2)}
		for _, v := range regs[a : a+n] {
			q = add16(q, v)
		}
		return q
	case 5, 6:
		if len(p) != 5 {
			return bad()
		}
		a, v := int(u16(p[1:])), u16(p[3:])
		if fc == 5 {
			if v != 0 && v != 0xff00 {
				return bad()
			}
			b.Coil[a] = v != 0
		} else {
			b.Holding[a] = v
		}
		return bytes.Clone(p)
	case 15, 16:
		if len(p) < 6 {
			return bad()
		}
		a, n, bc := int(u16(p[1:])), int(u16(p[3:])), int(p[5])
		limit := 123
		expected := n * 2
		if fc == 15 {
			limit = 1968
			expected = (n + 7) / 8
		}
		if n < 1 || n > limit || bc != expected || len(p) != 6+bc {
			return bad()
		}
		if !validRange(a, n) {
			return addrbad()
		}
		if fc == 15 {
			for i := 0; i < n; i++ {
				b.Coil[a+i] = p[6+i/8]&(1<<uint(i%8)) != 0
			}
		} else {
			for i := 0; i < n; i++ {
				b.Holding[a+i] = u16(p[6+i*2:])
			}
		}
		return bytes.Clone(p[:5])
	case 22:
		if len(p) != 7 {
			return bad()
		}
		a := int(u16(p[1:]))
		and, or := u16(p[3:]), u16(p[5:])
		b.Holding[a] = (b.Holding[a] & and) | (or &^ and)
		return bytes.Clone(p)
	case 23:
		if len(p) < 10 {
			return bad()
		}
		ra, rn, wa, wn, bc := int(u16(p[1:])), int(u16(p[3:])), int(u16(p[5:])), int(u16(p[7:])), int(p[9])
		if rn < 1 || rn > 125 || wn < 1 || wn > 121 || bc != wn*2 || len(p) != 10+bc {
			return bad()
		}
		if !validRange(ra, rn) || !validRange(wa, wn) {
			return addrbad()
		}
		for i := 0; i < wn; i++ {
			b.Holding[wa+i] = u16(p[10+2*i:])
		}
		q := []byte{fc, byte(rn * 2)}
		for _, v := range b.Holding[ra : ra+rn] {
			q = add16(q, v)
		}
		return q
	case 8:
		if len(p) != 5 || u16(p[1:]) != 0 {
			return except(fc, 1)
		}
		return bytes.Clone(p)
	default:
		return except(fc, 1)
	}
}
func crc(b []byte) uint16 {
	c := uint16(0xffff)
	for _, v := range b {
		c ^= uint16(v)
		for j := 0; j < 8; j++ {
			if c&1 != 0 {
				c = (c >> 1) ^ 0xa001
			} else {
				c >>= 1
			}
		}
	}
	return c
}
func lrc(b []byte) byte {
	var sum byte
	for _, v := range b {
		sum += v
	}
	return -sum
}

type Frame struct {
	Unit byte
	Tx   uint16
	PDU  []byte
}

func decode(mode string, b []byte) (Frame, error) {
	fail := func(e string) (Frame, error) { return Frame{}, fmt.Errorf("%s", e) }
	switch mode {
	case "TCP":
		if len(b) < 8 || len(b) > 260 || u16(b[2:]) != 0 || int(u16(b[4:])) != len(b)-6 {
			return fail("MBAP 长度或协议编号错误")
		}
		return Frame{b[6], u16(b), bytes.Clone(b[7:])}, nil
	case "RTU":
		if len(b) < 4 || len(b) > 256 || crc(b[:len(b)-2]) != binary.LittleEndian.Uint16(b[len(b)-2:]) {
			return fail("RTU CRC 或长度错误")
		}
		return Frame{b[0], 0, bytes.Clone(b[1 : len(b)-2])}, nil
	case "ASCII":
		if len(b) < 9 || len(b) > 513 || b[0] != ':' || !bytes.HasSuffix(b, []byte("\r\n")) {
			return fail("ASCII 起止符或长度错误")
		}
		d, err := hex.DecodeString(string(b[1 : len(b)-2]))
		if err != nil || len(d) < 3 || len(d) > 255 || lrc(d[:len(d)-1]) != d[len(d)-1] {
			return fail("ASCII 十六进制或 LRC 错误")
		}
		return Frame{d[0], 0, d[1 : len(d)-1]}, nil
	}
	return fail("未知协议")
}
func encode(mode string, f Frame) []byte {
	d := append([]byte{f.Unit}, f.PDU...)
	switch mode {
	case "TCP":
		b := add16(nil, f.Tx)
		b = add16(b, 0)
		b = add16(b, uint16(len(d)))
		return append(b, d...)
	case "RTU":
		return binary.LittleEndian.AppendUint16(d, crc(d))
	case "ASCII":
		d = append(d, lrc(d))
		return []byte(":" + string(bytes.ToUpper([]byte(hex.EncodeToString(d)))) + "\r\n")
	}
	return nil
}

// RTU request length for implemented fixed and variable-length function codes.
// Unknown functions are dispatched at an inter-frame idle gap, never guessed.
func rtuLength(b []byte) int {
	if len(b) < 2 {
		return 0
	}
	switch b[1] {
	case 1, 2, 3, 4, 5, 6, 8:
		return 8
	case 22:
		return 10
	case 15, 16:
		if len(b) >= 7 {
			return 9 + int(b[6])
		}
	case 23:
		if len(b) >= 11 {
			return 13 + int(b[10])
		}
	default:
		return -1
	}
	return 0
}

type Framer struct {
	Mode string
	buf  []byte
}

func (f *Framer) feed(b []byte, idle bool) [][]byte {
	f.buf = append(f.buf, b...)
	var out [][]byte
	for len(f.buf) > 0 {
		n := 0
		switch f.Mode {
		case "TCP":
			if len(f.buf) >= 6 {
				ln := int(u16(f.buf[4:]))
				if ln < 2 || ln > 254 || u16(f.buf[2:]) != 0 {
					f.buf = nil
					return out
				}
				n = 6 + ln
			}
		case "ASCII":
			i := bytes.IndexByte(f.buf, ':')
			if i < 0 {
				f.buf = nil
				return out
			}
			f.buf = f.buf[i:]
			if j := bytes.Index(f.buf, []byte("\r\n")); j >= 0 {
				n = j + 2
			}
		case "RTU":
			n = rtuLength(f.buf)
			if n < 0 && idle {
				n = len(f.buf)
			}
			if n > 256 {
				f.buf = nil
				return out
			}
		}
		if n <= 0 || len(f.buf) < n {
			if idle && f.Mode == "RTU" {
				out = append(out, bytes.Clone(f.buf))
				f.buf = nil
			}
			break
		}
		out = append(out, bytes.Clone(f.buf[:n]))
		f.buf = f.buf[n:]
	}
	if len(f.buf) > 1024 {
		f.buf = nil
	}
	return out
}
