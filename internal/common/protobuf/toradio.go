package protobuf

import "math/rand"

// encodeVarint encodes a uint64 as protobuf varint
func encodeVarint(v uint64) []byte {
	var buf [10]byte
	n := 0
	for v >= 0x80 {
		buf[n] = byte(v&0x7f) | 0x80
		v >>= 7
		n++
	}
	buf[n] = byte(v)
	return buf[:n+1]
}

// WantConfig generates a ToRadio packet requesting config. Used for querying node id for mDNS advertising
func WantConfig() []byte {
	nonce := rand.Uint32()

	// field 3, wire type 0 (varint) → tag = (3 << 3) | 0 = 24 = 0x18
	tag := encodeVarint(24)
	val := encodeVarint(uint64(nonce))

	pkt := append(tag, val...)
	return pkt
}
