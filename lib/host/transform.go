package host

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/dendrascience/dendra-code-library/lib/abi"
)

// Strawman payload_transform layout (demo 3.2). Not a design.
const (
	rowCap      = 64
	rowStrCap   = 16384
	rowHdrSize  = 16 // Len i32, pad, Time i64
	rowSlotSize = 40 // Type, NameOff, NameLen, StrOff, StrLen, pad (i32 each), Bits i64, Num f64
)

// Field is one named value in an inbound row.
type Field struct {
	Name  string    `json:"name"`
	Value abi.Value `json:"value"`
}

// Row is one inbound record, in field order.
type Row []Field

// Transform is a running payload_transform module.
type Transform struct {
	ctx  context.Context
	m    *Module
	logs LogFunc
	inst *Instance

	inHdr, inSlots, inStr, outHdr, outSlots, outStr, attr, attrStr uint32
	slots, strArea                                                 []byte
}

// NewTransform starts a payload_transform instance. logs may be nil.
func (m *Module) NewTransform(ctx context.Context, logs LogFunc) (*Transform, error) {
	if p := m.Contract.Profile(); p != abi.ProfilePayloadTransform {
		return nil, &ProfileError{Want: abi.ProfilePayloadTransform, Got: p}
	}
	t := &Transform{ctx: ctx, m: m, logs: logs}
	return t, t.start()
}

func (t *Transform) start() error {
	inst, err := t.m.instantiate(t.ctx, t.logs)
	if err != nil {
		return err
	}
	for name, p := range map[string]*uint32{
		"dendra_row_in": &t.inHdr, "dendra_row_in_slots": &t.inSlots, "dendra_row_in_str": &t.inStr,
		"dendra_row_out": &t.outHdr, "dendra_row_out_slots": &t.outSlots, "dendra_row_out_str": &t.outStr,
		"dendra_attr": &t.attr, "dendra_attr_str": &t.attrStr,
	} {
		if *p, err = inst.Ptr(name); err != nil {
			inst.close()
			return err
		}
	}
	t.inst = inst
	return t.writeAttributes()
}

// Close stops the instance.
func (t *Transform) Close() {
	if t.inst != nil {
		t.inst.close()
	}
}

// Bind writes attributes the same way Function.Bind does.
func (t *Transform) Bind(attrs map[string]Attribute) error {
	slots, area, err := encodeAttributes(t.m.Contract, attrs, t.m.h.canon)
	if err != nil {
		return err
	}
	t.slots, t.strArea = slots, area
	return t.writeAttributes()
}

func (t *Transform) writeAttributes() error {
	mem := t.inst.mem
	if len(t.slots) > 0 && !mem.Write(t.attr, t.slots) {
		return errors.New("write attribute slots")
	}
	if len(t.strArea) > 0 && !mem.Write(t.attrStr, t.strArea) {
		return errors.New("write attribute strings")
	}
	return nil
}

// Run transforms one row. keep is false when the function rejects the row.
func (t *Transform) Run(row Row, timeUnixMilli int64) (out Row, keep bool, err error) {
	if len(row) > rowCap {
		return nil, false, fmt.Errorf("row has %d fields; the limit is %d", len(row), rowCap)
	}
	slots := make([]byte, len(row)*rowSlotSize)
	var area []byte
	put := func(s string) (uint32, uint32) {
		off := len(area)
		area = append(area, s...)
		return uint32(off), uint32(len(s))
	}
	for i, f := range row {
		if f.Value.IsSpecial() {
			return nil, false, fmt.Errorf("field %s is %s; an inbound record never carries a special value", f.Name, f.Value.Text())
		}
		s := slots[i*rowSlotSize:]
		binary.LittleEndian.PutUint32(s[0:], uint32(f.Value.Type))
		no, nl := put(f.Name)
		binary.LittleEndian.PutUint32(s[4:], no)
		binary.LittleEndian.PutUint32(s[8:], nl)
		if f.Value.Type == abi.FieldTypeString {
			so, sl := put(f.Value.Str)
			binary.LittleEndian.PutUint32(s[12:], so)
			binary.LittleEndian.PutUint32(s[16:], sl)
		}
		binary.LittleEndian.PutUint64(s[24:], uint64(f.Value.Bits))
		binary.LittleEndian.PutUint64(s[32:], math.Float64bits(f.Value.Num))
	}
	if len(area) > rowStrCap {
		return nil, false, fmt.Errorf("row text is %d bytes; the limit is %d", len(area), rowStrCap)
	}
	var hdr [rowHdrSize]byte
	binary.LittleEndian.PutUint32(hdr[0:], uint32(len(row)))
	binary.LittleEndian.PutUint64(hdr[8:], uint64(timeUnixMilli))
	mem := t.inst.mem
	if !mem.Write(t.inHdr, hdr[:]) || (len(slots) > 0 && !mem.Write(t.inSlots, slots)) || (len(area) > 0 && !mem.Write(t.inStr, area)) {
		return nil, false, errors.New("write row")
	}
	ok, err := t.inst.call("transform")
	if err != nil {
		t.inst.close()
		if rerr := t.start(); rerr != nil {
			return nil, false, errors.Join(err, rerr)
		}
		return nil, false, err
	}
	if ok == 0 {
		return nil, false, nil
	}
	n, _ := mem.ReadUint32Le(t.outHdr)
	if n > rowCap {
		return nil, false, fmt.Errorf("transform wrote %d fields", n)
	}
	raw, _ := mem.Read(t.outSlots, n*rowSlotSize)
	strs, _ := mem.Read(t.outStr, rowStrCap)
	text := func(off, l uint32) (string, error) {
		if uint64(off)+uint64(l) > rowStrCap {
			return "", errors.New("transform wrote a string outside its area")
		}
		return string(strs[off : off+l]), nil
	}
	out = make(Row, n)
	for i := range out {
		s := raw[i*rowSlotSize:]
		typ := abi.FieldType(binary.LittleEndian.Uint32(s[0:]))
		name, err := text(binary.LittleEndian.Uint32(s[4:]), binary.LittleEndian.Uint32(s[8:]))
		if err != nil {
			return nil, false, err
		}
		v := abi.Value{Type: typ}
		switch typ {
		case abi.FieldTypeDouble:
			v.Num = math.Float64frombits(binary.LittleEndian.Uint64(s[32:]))
		case abi.FieldTypeString:
			if v.Str, err = text(binary.LittleEndian.Uint32(s[12:]), binary.LittleEndian.Uint32(s[16:])); err != nil {
				return nil, false, err
			}
		case 0:
		default:
			v.Bits = int64(binary.LittleEndian.Uint64(s[24:]))
		}
		out[i] = Field{Name: name, Value: v}
	}
	return out, true, nil
}
