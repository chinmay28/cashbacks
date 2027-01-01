// Package ids makes the ids the server hands out: UUID version 7 strings.
//
// A version 7 id starts with its creation time, so ids sort in the order they
// were made. SQL that breaks ties on id relies on that.
package ids

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

var (
	mu     sync.Mutex
	lastMS int64
	seq    uint16 // 12 bits, counts ids made within one millisecond
)

// New returns a new id. Ids made within one millisecond still sort in the
// order they were made.
func New() string {
	var b [16]byte
	if _, err := rand.Read(b[6:]); err != nil {
		panic(err)
	}
	mu.Lock()
	ms := time.Now().UnixMilli()
	if ms <= lastMS {
		ms = lastMS
		seq++
		if seq > 0x0fff {
			ms++
			seq = 0
		}
	} else {
		// Start low, so that a burst has room to count up.
		seq = uint16(b[7])
	}
	lastMS = ms
	s := seq
	mu.Unlock()

	b[0], b[1], b[2] = byte(ms>>40), byte(ms>>32), byte(ms>>24)
	b[3], b[4], b[5] = byte(ms>>16), byte(ms>>8), byte(ms)
	b[6] = 0x70 | byte(s>>8)&0x0f
	b[7] = byte(s)
	b[8] = 0x80 | b[8]&0x3f

	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:])
}
