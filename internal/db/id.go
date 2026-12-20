package db

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"time"
)

const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewID generates a 26-character lexicographically sortable ULID string using crypto/rand.
func NewID() string {
	now := uint64(time.Now().UTC().UnixMilli()) // #nosec G115 -- UnixMilli is positive for current timestamps
	var entropy [10]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		panic(fmt.Sprintf("reading crypto/rand for ULID: %v", err))
	}

	var b [16]byte
	// 48-bit big-endian timestamp in milliseconds.
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], now)
	copy(b[0:6], ts[2:8])
	copy(b[6:16], entropy[:])

	return encodeULID(b)
}

func encodeULID(b [16]byte) string {
	var out [26]byte
	// Timestamp (10 chars)
	out[0] = crockfordAlphabet[(b[0]&224)>>5]
	out[1] = crockfordAlphabet[b[0]&31]
	out[2] = crockfordAlphabet[(b[1]&248)>>3]
	out[3] = crockfordAlphabet[((b[1]&7)<<2)|((b[2]&192)>>6)]
	out[4] = crockfordAlphabet[(b[2]&62)>>1]
	out[5] = crockfordAlphabet[((b[2]&1)<<4)|((b[3]&240)>>4)]
	out[6] = crockfordAlphabet[((b[3]&15)<<1)|((b[4]&128)>>7)]
	out[7] = crockfordAlphabet[(b[4]&124)>>2]
	out[8] = crockfordAlphabet[((b[4]&3)<<3)|((b[5]&224)>>5)]
	out[9] = crockfordAlphabet[b[5]&31]

	// Entropy (16 chars)
	out[10] = crockfordAlphabet[(b[6]&248)>>3]
	out[11] = crockfordAlphabet[((b[6]&7)<<2)|((b[7]&192)>>6)]
	out[12] = crockfordAlphabet[(b[7]&62)>>1]
	out[13] = crockfordAlphabet[((b[7]&1)<<4)|((b[8]&240)>>4)]
	out[14] = crockfordAlphabet[((b[8]&15)<<1)|((b[9]&128)>>7)]
	out[15] = crockfordAlphabet[(b[9]&124)>>2]
	out[16] = crockfordAlphabet[((b[9]&3)<<3)|((b[10]&224)>>5)]
	out[17] = crockfordAlphabet[b[10]&31]
	out[18] = crockfordAlphabet[(b[11]&248)>>3]
	out[19] = crockfordAlphabet[((b[11]&7)<<2)|((b[12]&192)>>6)]
	out[20] = crockfordAlphabet[(b[12]&62)>>1]
	out[21] = crockfordAlphabet[((b[12]&1)<<4)|((b[13]&240)>>4)]
	out[22] = crockfordAlphabet[((b[13]&15)<<1)|((b[14]&128)>>7)]
	out[23] = crockfordAlphabet[(b[14]&124)>>2]
	out[24] = crockfordAlphabet[((b[14]&3)<<3)|((b[15]&224)>>5)]
	out[25] = crockfordAlphabet[b[15]&31]

	return string(out[:])
}

// NowUTC returns the current UTC timestamp formatted in RFC3339Nano.
func NowUTC() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// FormatTimeUTC formats a time value in UTC RFC3339Nano.
func FormatTimeUTC(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// ParseTimeUTC parses an RFC3339Nano (or RFC3339) UTC timestamp string.
func ParseTimeUTC(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parsing UTC timestamp %q: %w", s, err)
	}
	return t.UTC(), nil
}
