package protobuf

import (
	"errors"
	"fmt"
)

type FromRadio struct {
	MeshPacket *MeshPacket
	MyNodeInfo *MyNodeInfo
}

type MeshPacket struct{}

type MyNodeInfo struct {
	MyNodeNum uint32
	PioEnv    string
}

func readVarint(b []byte) (uint64, int) {
	var x uint64
	var s uint
	for i, c := range b {
		x |= uint64(c&0x7f) << s
		if c < 0x80 {
			return x, i + 1
		}
		s += 7
		if s >= 64 {
			return 0, -1
		}
	}
	return 0, -1
}

func skipField(b []byte, wireType uint64) (int, error) {
	switch wireType {
	case 0:
		_, n := readVarint(b)
		if n < 0 {
			return 0, errors.New("bad varint")
		}
		return n, nil
	case 1:
		if len(b) < 8 {
			return 0, errors.New("not enough bytes for 64-bit field")
		}
		return 8, nil
	case 2:
		length, n := readVarint(b)
		if n < 0 {
			return 0, errors.New("bad varint for length")
		}
		total := n + int(length)
		if len(b) < total {
			return 0, errors.New("not enough bytes for length-delimited field")
		}
		return total, nil
	case 5:
		if len(b) < 4 {
			return 0, errors.New("not enough bytes for 32-bit field")
		}
		return 4, nil
	default:
		return 0, fmt.Errorf("unknown wire type %d", wireType)
	}
}

func readLengthDelimited(b []byte) ([]byte, int, error) {
	length, n := readVarint(b)
	if n < 0 {
		return nil, 0, errors.New("bad varint")
	}
	end := n + int(length)
	if len(b) < end {
		return nil, 0, errors.New("not enough bytes")
	}
	return b[n:end], end, nil
}

func parseMyNodeInfo(b []byte) (*MyNodeInfo, error) {
	info := &MyNodeInfo{}
	for len(b) > 0 {
		tag, n := readVarint(b)
		if n < 0 {
			return nil, errors.New("bad tag varint")
		}
		b = b[n:]
		fieldNum, wireType := tag>>3, tag&0x7

		switch fieldNum {
		case 1: // my_node_num
			v, n := readVarint(b)
			if n < 0 {
				return nil, errors.New("bad varint")
			}
			info.MyNodeNum = uint32(v)
			b = b[n:]
		case 13: // pio_env
			data, n, err := readLengthDelimited(b)
			if err != nil {
				return nil, err
			}
			info.PioEnv = string(data)
			b = b[n:]
		default:
			n, err := skipField(b, wireType)
			if err != nil {
				return nil, err
			}
			b = b[n:]
		}
	}
	return info, nil
}

func ParseFromRadio(b []byte) (*FromRadio, error) {
	result := &FromRadio{}
	for len(b) > 0 {
		tag, n := readVarint(b)
		if n < 0 {
			return nil, errors.New("bad tag varint")
		}
		b = b[n:]
		fieldNum, wireType := tag>>3, tag&0x7

		switch fieldNum {
		case 2: // mesh_packet
			result.MeshPacket = &MeshPacket{}
			n, err := skipField(b, wireType)
			if err != nil {
				return nil, err
			}
			b = b[n:]
		case 3: // my_info
			data, n, err := readLengthDelimited(b)
			if err != nil {
				return nil, err
			}
			result.MyNodeInfo, err = parseMyNodeInfo(data)
			if err != nil {
				return nil, err
			}
			b = b[n:]
		default:
			n, err := skipField(b, wireType)
			if err != nil {
				return nil, err
			}
			b = b[n:]
		}
	}
	return result, nil
}
