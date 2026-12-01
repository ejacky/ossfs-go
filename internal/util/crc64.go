package util

import (
	"encoding/base64"
	"hash/crc64"
)

var base64Std = base64.StdEncoding

var crc64Table = crc64.MakeTable(crc64.ECMA)

// CRC64ECMA computes the CRC64-ECMA checksum (OSS crc64ecma) of b.
func CRC64ECMA(b []byte) uint64 {
	return crc64.Checksum(b, crc64Table)
}

// CRC64ECMAReset returns a hash for streaming use.
func CRC64ECMAReset() interface {
	Write(p []byte) (int, error)
	Sum64() uint64
} {
	return crc64.New(crc64Table)
}
