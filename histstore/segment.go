// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
)

// On-disk format version this build reads and writes. A segment, marks or input file with a
// larger version makes its world "newer format": skipped, never touched.
const FormatVersion = 1

const (
	headerSize = 32
	footerSize = 32

	segMagic    = "WPHS"
	footerMagic = "WPHF"
	marksMagic  = "WPHM"
	inputMagic  = "WPHI"
	sideHdrSize = 8

	segRawExt    = ".wphs"
	segSealedExt = ".wphs.zst"
	hdrCompress  = 1 // header flag: the body is one zstd frame and a footer follows
)

type segHeader struct {
	version  int
	flags    byte
	baseTime int64 // microseconds: record times are stored as deltas from it
	first    uint64
}

func putHeader(h segHeader) []byte {
	b := make([]byte, headerSize)
	copy(b, segMagic)
	b[4] = byte(h.version)
	b[5] = h.flags
	binary.LittleEndian.PutUint64(b[8:], uint64(h.baseTime))
	binary.LittleEndian.PutUint64(b[16:], h.first)
	binary.LittleEndian.PutUint32(b[24:], crc32.Checksum(b[:24], crcTable))
	return b
}

var errBadHeader = errors.New("histstore: bad segment header")

// parseHeader checks magic and crc. A header of a newer version is returned with its version so
// the caller can tell "newer" from "damaged" (the crc covers the version byte, so a newer build's
// header still verifies).
func parseHeader(b []byte) (segHeader, error) {
	if len(b) < headerSize || string(b[:4]) != segMagic {
		return segHeader{}, errBadHeader
	}
	if binary.LittleEndian.Uint32(b[24:]) != crc32.Checksum(b[:24], crcTable) {
		return segHeader{}, errBadHeader
	}
	return segHeader{version: int(b[4]), flags: b[5], baseTime: int64(binary.LittleEndian.Uint64(b[8:])), first: binary.LittleEndian.Uint64(b[16:])}, nil
}

type segFooter struct {
	last    uint64
	lines   uint32
	lastT   int64
	rawSize uint32 // bytes of the record area before compression
}

func putFooter(f segFooter) []byte {
	b := make([]byte, footerSize)
	copy(b, footerMagic)
	binary.LittleEndian.PutUint64(b[4:], f.last)
	binary.LittleEndian.PutUint32(b[12:], f.lines)
	binary.LittleEndian.PutUint64(b[16:], uint64(f.lastT))
	binary.LittleEndian.PutUint32(b[24:], f.rawSize)
	binary.LittleEndian.PutUint32(b[28:], crc32.Checksum(b[:28], crcTable))
	return b
}

func parseFooter(b []byte) (segFooter, error) {
	if len(b) < footerSize || string(b[:4]) != footerMagic ||
		binary.LittleEndian.Uint32(b[28:]) != crc32.Checksum(b[:28], crcTable) {
		return segFooter{}, errBadHeader
	}
	return segFooter{last: binary.LittleEndian.Uint64(b[4:]), lines: binary.LittleEndian.Uint32(b[12:]),
		lastT: int64(binary.LittleEndian.Uint64(b[16:])), rawSize: binary.LittleEndian.Uint32(b[24:])}, nil
}

func segName(first uint64, sealed bool) string {
	if sealed {
		return fmt.Sprintf("seg-%012d%s", first, segSealedExt)
	}
	return fmt.Sprintf("seg-%012d%s", first, segRawExt)
}

// parseSegName recognises seg-<digits>.wphs and .wphs.zst (and the .tmp and .bad forms, reported
// through suffix).
func parseSegName(name string) (first uint64, suffix string, ok bool) {
	if !strings.HasPrefix(name, "seg-") {
		return 0, "", false
	}
	rest := name[4:]
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i == 0 || i > 19 {
		return 0, "", false
	}
	n, err := strconv.ParseUint(rest[:i], 10, 64)
	if err != nil {
		return 0, "", false
	}
	switch suf := rest[i:]; suf {
	case segRawExt, segSealedExt, segSealedExt + ".tmp", segRawExt + ".bad", segSealedExt + ".bad":
		return n, suf, true
	}
	return 0, "", false
}

func sideHeader(magic string) []byte {
	b := make([]byte, sideHdrSize)
	copy(b, magic)
	b[4] = FormatVersion
	return b
}

// checkSide validates a marks or input file header; version is what the file declares.
func checkSide(b []byte, magic string) (version int, ok bool) {
	if len(b) < sideHdrSize || string(b[:4]) != magic {
		return 0, false
	}
	return int(b[4]), true
}
