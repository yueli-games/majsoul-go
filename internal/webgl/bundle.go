// Package webgl reads only the bounded UnityFS metadata and named text
// assets used by the official WebGL client. It never executes game code.
package webgl

import (
	"bytes"
	"encoding/binary"
	"errors"
	"regexp"

	"github.com/pierrec/lz4/v4"
)

var errFormat = errors.New("invalid WebGL bundle")

const (
	MaxManifest = 4 << 20
	MaxBundle   = 4 << 20
	maxDecoded  = 12 << 20
)

var be = binary.BigEndian
var le = binary.LittleEndian

func unpack(dst, src []byte, flags uint16) bool {
	switch flags {
	case 0:
		if len(src) != len(dst) {
			return false
		}
		copy(dst, src)
		return true
	case 2, 3:
		n, err := lz4.UncompressBlock(src, dst)
		return err == nil && n == len(dst)
	}
	return false
}

func align(n int) int { return (n + 3) &^ 3 }

// Decode accepts a single little-endian Unity serialized file (format 22).
// Only block indices at the front and raw or LZ4 data are supported.
func Decode(src []byte) ([]byte, error) {
	if len(src) < 48 || len(src) > MaxBundle || string(src[:8]) != "UnityFS\x00" || be.Uint32(src[8:]) != 8 {
		return nil, errFormat
	}
	p := 12
	for range 2 {
		n := bytes.IndexByte(src[p:], 0)
		if n < 1 || n > 64 {
			return nil, errFormat
		}
		p += n + 1
	}
	if p+20 > len(src) || be.Uint64(src[p:]) != uint64(len(src)) {
		return nil, errFormat
	}
	compressed, plain, flags := int(be.Uint32(src[p+8:])), int(be.Uint32(src[p+12:])), be.Uint32(src[p+16:])
	p = (p + 20 + 15) &^ 15
	if flags&^uint32(0x3f) != 0x240 || compressed <= 0 || compressed > len(src)-p || plain < 24 || plain > 65536 {
		return nil, errFormat
	}
	idx := make([]byte, plain)
	if !unpack(idx, src[p:p+compressed], uint16(flags&63)) {
		return nil, errFormat
	}
	p = (p + compressed + 15) &^ 15
	blocks := int(be.Uint32(idx[16:]))
	if blocks < 1 || blocks > 512 || 20+10*blocks+24 > len(idx) {
		return nil, errFormat
	}
	node := idx[20+10*blocks:]
	total := be.Uint64(node[12:])
	if be.Uint32(node) != 1 || be.Uint64(node[4:]) != 0 || total < 48 || total > maxDecoded || be.Uint32(node[20:]) != 4 {
		return nil, errFormat
	}
	out := make([]byte, int(total))
	written := 0
	for j := range blocks {
		row := idx[20+10*j:]
		n, m := int(be.Uint32(row)), int(be.Uint32(row[4:]))
		if n <= 0 || m <= 0 || n > len(out)-written || m > len(src)-p || !unpack(out[written:written+n], src[p:p+m], be.Uint16(row[8:])) {
			return nil, errFormat
		}
		written += n
		p += m
	}
	if p != len(src) || written != len(out) || be.Uint32(out[8:]) != 22 || out[16] != 0 || be.Uint64(out[24:]) != total {
		return nil, errFormat
	}
	off := be.Uint64(out[32:])
	if off < 48 || off >= total || off%4 != 0 {
		return nil, errFormat
	}
	return out[off:], nil
}

// Unity stores a four-byte length, a string padded to a word boundary,
// then either a file size or an index into the bundle table.
type cursor []byte

func (c *cursor) number() int {
	if len(*c) < 4 {
		return -1
	}
	n := le.Uint32(*c)
	*c = (*c)[4:]
	return int(n)
}
func (c *cursor) name() []byte {
	n := c.number()
	if n < 1 || n > 2048 || align(n) > len(*c) {
		return nil
	}
	value := (*c)[:n]
	*c = (*c)[align(n):]
	return value
}

type File struct {
	Name string
	Size int
}

var fileName = regexp.MustCompile("^[-a-zA-Z0-9_@$]+\\.majset$")

// Lookup returns only the references requested by the caller. Missing
// optional assets remain absent. Never use a manifest path as a URL.
func Lookup(data []byte, paths []string) (map[string]File, error) {
	c := cursor(data)
	// The serialized MonoBehaviour begins with its object references and
	// the aligned name. The outer asset bundle can precede it in the file.
	marker := []byte("\x0c\x00\x00\x00BundleInfoSO")
	pos := bytes.LastIndex(data, marker)
	if pos < 0 || pos%4 != 0 {
		return nil, errFormat
	}
	c = c[pos+len(marker):]
	n := c.number()
	if n < 1 || n > 65536 || n > len(c)/12 {
		return nil, errFormat
	}
	table := make([]File, n)
	for i := range table {
		name := c.name()
		size := c.number()
		if len(name) == 0 || size < 0 {
			return nil, errFormat
		}
		table[i] = File{string(name), size}
	}
	m := c.number()
	if m < 1 || m > 250000 || m > len(c)/12 {
		return nil, errFormat
	}
	wanted := make(map[string]bool, len(paths))
	for _, s := range paths {
		wanted[s] = true
	}
	files := make(map[string]File)
	for range m {
		name := c.name()
		index := c.number()
		if len(name) == 0 || index < 0 || index >= len(table) {
			return nil, errFormat
		}
		if !wanted[string(name)] {
			continue
		}
		f := table[index]
		if _, dup := files[string(name)]; dup || len(f.Name) > 180 || !fileName.MatchString(f.Name) || f.Size <= 0 || f.Size > MaxBundle {
			return nil, errFormat
		}
		files[string(name)] = f
	}
	return files, nil
}

// Text returns the exact serialized bytes. No interpretation of Lua is needed.
func Text(data []byte, name string) ([]byte, error) {
	key := le.AppendUint32(nil, uint32(len(name)))
	key = append(key, name...)
	i := bytes.Index(data, key)
	if i < 0 || i%4 != 0 || bytes.Contains(data[i+len(key):], key) {
		return nil, errFormat
	}
	i = align(i + len(key))
	if i+4 > len(data) {
		return nil, errFormat
	}
	n := int(le.Uint32(data[i:]))
	if n <= 0 || n > len(data)-i-4 {
		return nil, errFormat
	}
	return data[i+4 : i+4+n], nil
}
