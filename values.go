package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

type ValueRequest struct {
	Unit    int    `json:"unit"`
	Area    string `json:"area"`
	Address int    `json:"address"`
	Type    string `json:"type"`
	Order   string `json:"order"`
	Length  int    `json:"length"`
	Value   string `json:"value"`
}

func getArea(b *Bank, a string) ([]bool, []uint16, error) {
	switch a {
	case "coil":
		return b.Coil[:], nil, nil
	case "discrete":
		return b.Discrete[:], nil, nil
	case "holding":
		return nil, b.Holding[:], nil
	case "input":
		return nil, b.Input[:], nil
	}
	return nil, nil, fmt.Errorf("未知寄存器区")
}
func sizeFor(t string, n int) (int, error) {
	switch t {
	case "bool", "int16", "uint16", "hex16":
		return 1, nil
	case "int32", "uint32", "float32":
		return 2, nil
	case "int64", "uint64", "float64":
		return 4, nil
	case "string", "registers":
		if n < 1 || n > 1024 {
			return 0, fmt.Errorf("长度为 1–1024 个寄存器/点")
		}
		return n, nil
	}
	return 0, fmt.Errorf("未知数据类型")
}
func reorder(b []byte, o string) error {
	// Involutions: word reversal and byte swap (both directions).
	switch o {
	case "ABCD":
	case "BADC":
	case "CDAB":
	case "DCBA":
	default:
		return fmt.Errorf("未知字节顺序")
	}
	if o == "CDAB" || o == "DCBA" {
		for i, j := 0, len(b)-2; i < j; i, j = i+2, j-2 {
			b[i], b[j] = b[j], b[i]
			b[i+1], b[j+1] = b[j+1], b[i+1]
		}
	}
	if o == "BADC" || o == "DCBA" {
		for i := 0; i+1 < len(b); i += 2 {
			b[i], b[i+1] = b[i+1], b[i]
		}
	}
	return nil
}
func pack(q ValueRequest, n int) ([]uint16, error) {
	v := strings.TrimSpace(q.Value)
	buf := make([]byte, n*2)
	var u uint64
	var err error
	switch q.Type {
	case "registers":
		ls := strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\n' || r == '\t' })
		if len(ls) != n {
			return nil, fmt.Errorf("需要 %d 个数值", n)
		}
		for i, x := range ls {
			r, e := strconv.ParseUint(x, 10, 16)
			if strings.HasPrefix(strings.ToLower(x), "0x") {
				r, e = strconv.ParseUint(x[2:], 16, 16)
			}
			if e != nil {
				return nil, fmt.Errorf("第 %d 项不在 0–65535", i+1)
			}
			binary.BigEndian.PutUint16(buf[i*2:], uint16(r))
		}
		goto done
	case "string":
		if !utf8.ValidString(q.Value) || len([]byte(q.Value)) > len(buf) {
			return nil, fmt.Errorf("UTF-8 字符串超过 %d 字节", len(buf))
		}
		copy(buf, []byte(q.Value))
		goto done
	case "hex16":
		u, err = strconv.ParseUint(strings.TrimPrefix(strings.ToLower(v), "0x"), 16, 16)
	case "int16", "int32", "int64":
		var x int64
		x, err = strconv.ParseInt(v, 10, n*16)
		u = uint64(x)
	case "uint16", "uint32", "uint64":
		u, err = strconv.ParseUint(v, 10, n*16)
	case "float32", "float64":
		var x float64
		x, err = strconv.ParseFloat(v, n*16)
		if err == nil && (math.IsNaN(x) || math.IsInf(x, 0)) {
			err = fmt.Errorf("必须是有限浮点数")
		}
		if n == 2 {
			u = uint64(math.Float32bits(float32(x)))
		} else {
			u = math.Float64bits(x)
		}
	default:
		return nil, fmt.Errorf("寄存器不支持该类型")
	}
	if err != nil {
		return nil, fmt.Errorf("数值格式或范围不正确")
	}
	switch n {
	case 1:
		binary.BigEndian.PutUint16(buf, uint16(u))
	case 2:
		binary.BigEndian.PutUint32(buf, uint32(u))
	case 4:
		binary.BigEndian.PutUint64(buf, u)
	}
	if err = reorder(buf, q.Order); err != nil {
		return nil, err
	}
done:
	out := make([]uint16, n)
	for i := range out {
		out[i] = u16(buf[i*2:])
	}
	return out, nil
}
func unpack(q ValueRequest, regs []uint16) (string, error) {
	if q.Type == "registers" {
		v := make([]string, len(regs))
		for i, x := range regs {
			v[i] = strconv.Itoa(int(x))
		}
		return strings.Join(v, ", "), nil
	}
	buf := make([]byte, 0, len(regs)*2)
	for _, x := range regs {
		buf = add16(buf, x)
	}
	if q.Type == "string" {
		return strings.ToValidUTF8(strings.TrimRight(string(buf), "\x00"), "�"), nil
	}
	if err := reorder(buf, q.Order); err != nil {
		return "", err
	}
	switch q.Type {
	case "uint16":
		return strconv.FormatUint(uint64(u16(buf)), 10), nil
	case "hex16":
		return fmt.Sprintf("0x%04X", u16(buf)), nil
	case "int16":
		return strconv.FormatInt(int64(int16(u16(buf))), 10), nil
	case "uint32":
		return strconv.FormatUint(uint64(binary.BigEndian.Uint32(buf)), 10), nil
	case "int32":
		return strconv.FormatInt(int64(int32(binary.BigEndian.Uint32(buf))), 10), nil
	case "float32":
		return strconv.FormatFloat(float64(math.Float32frombits(binary.BigEndian.Uint32(buf))), 'g', -1, 32), nil
	case "uint64":
		return strconv.FormatUint(binary.BigEndian.Uint64(buf), 10), nil
	case "int64":
		return strconv.FormatInt(int64(binary.BigEndian.Uint64(buf)), 10), nil
	case "float64":
		return strconv.FormatFloat(math.Float64frombits(binary.BigEndian.Uint64(buf)), 'g', -1, 64), nil
	}
	return "", fmt.Errorf("类型不匹配")
}

type ValueResult struct {
	Value string   `json:"value"`
	Raw   []uint16 `json:"raw"`
}

func (s *Store) value(q ValueRequest, write bool) (ValueResult, error) {
	if q.Unit < 0 || q.Unit > 255 {
		return ValueResult{}, fmt.Errorf("从站编号无效")
	}
	n, e := sizeFor(q.Type, q.Length)
	if e != nil || !validRange(q.Address, n) {
		return ValueResult{}, fmt.Errorf("类型或地址范围无效（0–65535）")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.units[byte(q.Unit)]
	if b == nil {
		return ValueResult{}, fmt.Errorf("请先添加从站")
	}
	bits, regs, e := getArea(b, q.Area)
	if e != nil {
		return ValueResult{}, e
	}
	if bits != nil {
		if q.Type != "bool" && q.Type != "registers" {
			return ValueResult{}, fmt.Errorf("位区请选择 Bool 或批量")
		}
		if write {
			vals := strings.FieldsFunc(q.Value, func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\n' || r == '\t' })
			if len(vals) != n {
				return ValueResult{}, fmt.Errorf("位数量不匹配")
			}
			parsed := make([]bool, n)
			for i, x := range vals {
				switch strings.ToLower(x) {
				case "1", "true", "on":
					parsed[i] = true
				case "0", "false", "off":
				default:
					return ValueResult{}, fmt.Errorf("布尔值必须为 true/false 或 1/0")
				}
			}
			copy(bits[q.Address:q.Address+n], parsed)
		}
		raw := make([]uint16, n)
		vs := make([]string, n)
		for i, x := range bits[q.Address : q.Address+n] {
			vs[i] = "0"
			if x {
				raw[i] = 1
				vs[i] = "1"
			}
		}
		if q.Type == "bool" {
			vs[0] = strconv.FormatBool(raw[0] != 0)
		}
		return ValueResult{strings.Join(vs, ", "), raw}, nil
	}
	if q.Type == "bool" {
		return ValueResult{}, fmt.Errorf("寄存器区请选择数值/字符串")
	}
	if write {
		v, e := pack(q, n)
		if e != nil {
			return ValueResult{}, e
		}
		copy(regs[q.Address:q.Address+n], v)
	}
	raw := append([]uint16(nil), regs[q.Address:q.Address+n]...)
	v, e := unpack(q, raw)
	return ValueResult{v, raw}, e
}

type Snapshot struct {
	Version int            `json:"version"`
	Units   []UnitSnapshot `json:"units"`
}
type UnitSnapshot struct {
	ID             int `json:"id"`
	Coil, Discrete []int
	Holding, Input map[int]uint16
}

func (s *Store) snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r := Snapshot{Version: 1}
	for id, b := range s.units {
		u := UnitSnapshot{ID: int(id), Holding: map[int]uint16{}, Input: map[int]uint16{}}
		for i := 0; i < maxAddress; i++ {
			if b.Coil[i] {
				u.Coil = append(u.Coil, i)
			}
			if b.Discrete[i] {
				u.Discrete = append(u.Discrete, i)
			}
			if b.Holding[i] != 0 {
				u.Holding[i] = b.Holding[i]
			}
			if b.Input[i] != 0 {
				u.Input[i] = b.Input[i]
			}
		}
		r.Units = append(r.Units, u)
	}
	return r
}
func (s *Store) restore(r Snapshot) error {
	if r.Version != 1 || len(r.Units) < 1 || len(r.Units) > 32 {
		return fmt.Errorf("不支持的备份版本或从站数量")
	}
	next := map[byte]*Bank{}
	for _, u := range r.Units {
		if u.ID < 0 || u.ID > 255 || next[byte(u.ID)] != nil {
			return fmt.Errorf("无效从站编号")
		}
		b := &Bank{}
		for _, i := range u.Coil {
			if !validRange(i, 1) {
				return fmt.Errorf("无效地址")
			}
			b.Coil[i] = true
		}
		for _, i := range u.Discrete {
			if !validRange(i, 1) {
				return fmt.Errorf("无效地址")
			}
			b.Discrete[i] = true
		}
		for i, v := range u.Holding {
			if !validRange(i, 1) {
				return fmt.Errorf("无效地址")
			}
			b.Holding[i] = v
		}
		for i, v := range u.Input {
			if !validRange(i, 1) {
				return fmt.Errorf("无效地址")
			}
			b.Input[i] = v
		}
		next[byte(u.ID)] = b
	}
	s.mu.Lock()
	s.units = next
	s.mu.Unlock()
	return nil
}
