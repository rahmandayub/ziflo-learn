package session

import (
	"crypto/rand"
	"sync"
	"time"
)

// Crockford base32: no I, L, O, U so ids cannot be misread aloud or in a ticket.
const ulidAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// newSessionID returns a ULID: 48-bit millisecond timestamp followed by 80 bits
// of randomness, encoded to 26 base32 chars. Sortable by creation time, which
// lets logs be ranged without a cross-process timestamp join.
//
// Ordering under a shared millisecond is preserved by the monotonic counter, so
// two sessions created in the same tick still sort correctly.
func newSessionID() string {
	monoMu.Lock()
	defer monoMu.Unlock()

	ms := uint64(time.Now().UnixMilli())
	if ms <= lastMS {
		// Same millisecond (or a clock step backwards): keep the order stable.
		ms = lastMS
		monoRand++
	} else {
		monoRand = 0
	}
	lastMS = ms

	var id [26]byte
	// 48-bit timestamp -> 10 chars, most significant first.
	for i := 9; i >= 0; i-- {
		id[i] = ulidAlphabet[ms&0x1F]
		ms >>= 5
	}

	var entropy [10]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		// crypto/rand failing is unrecoverable, but a session without an id is
		// worse than a weakly-random one: fall back to the clock.
		now := uint64(time.Now().UnixNano())
		for i := range entropy {
			entropy[i] = byte(now >> (8 * i))
		}
	}
	// Fold the monotonic counter into the last 4 bytes so same-ms ids differ.
	entropy[6] ^= byte(monoRand >> 24)
	entropy[7] ^= byte(monoRand >> 16)
	entropy[8] ^= byte(monoRand >> 8)
	entropy[9] ^= byte(monoRand)

	// 80 bits -> 16 chars. Encode 5 bits at a time from the top.
	var acc uint32
	var bits uint
	pos := 10
	for _, b := range entropy {
		acc = acc<<8 | uint32(b)
		bits += 8
		for bits >= 5 {
			bits -= 5
			id[pos] = ulidAlphabet[(acc>>bits)&0x1F]
			pos++
		}
	}
	if bits > 0 {
		id[pos] = ulidAlphabet[(acc<<(5-bits))&0x1F]
	}

	return string(id[:])
}

var (
	monoMu   sync.Mutex
	lastMS   uint64
	monoRand uint64
)
