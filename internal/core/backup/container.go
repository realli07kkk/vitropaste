// Package backup implements the versioned local backup format.
package backup

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const Extension = ".vitropastebak"
const magic = "VITROPASTEBAK1"

var signatures = []string{magic, "EASY" + "PASTEBAK1", "ECO" + "PASTEBAK1"}

type header struct {
	Version int    `json:"formatVersion"`
	Mode    string `json:"mode"`
	KDF     struct {
		Algorithm   string `json:"algorithm"`
		Memory      uint32 `json:"memoryKib"`
		Time        uint32 `json:"timeCost"`
		Parallelism uint8  `json:"parallelism"`
		Salt        []int  `json:"salt"`
	} `json:"kdf"`
	Cipher struct {
		Algorithm string `json:"algorithm"`
		Nonce     []int  `json:"nonce"`
	} `json:"cipher"`
}

func Accepts(path string) bool {
	for _, prefix := range signatures {
		if strings.EqualFold(filepath.Ext(path), "."+strings.TrimSuffix(prefix, "1")) {
			return true
		}
	}
	return false
}
func intBytes(numbers []int, length int) ([]byte, error) {
	if len(numbers) != length {
		return nil, errors.New("invalid encrypted backup header length")
	}
	b := make([]byte, length)
	for i, n := range numbers {
		if n < 0 || n > 255 {
			return nil, errors.New("invalid encrypted backup header byte")
		}
		b[i] = byte(n)
	}
	return b, nil
}
func randomInts(length int) []int {
	b := make([]byte, length)
	rand.Read(b)
	n := make([]int, length)
	for i, v := range b {
		n[i] = int(v)
	}
	return n
}
func (h header) box(password string) (cipher.AEAD, []byte, error) {
	if h.Version != 1 || h.Mode != "encrypted" || h.KDF.Algorithm != "argon2id" || h.KDF.Memory != 65536 || h.KDF.Time != 3 || h.KDF.Parallelism != 1 || h.Cipher.Algorithm != "xchacha20poly1305" {
		return nil, nil, errors.New("unsupported encrypted backup parameters")
	}
	salt, err := intBytes(h.KDF.Salt, 16)
	if err != nil {
		return nil, nil, err
	}
	nonce, err := intBytes(h.Cipher.Nonce, chacha20poly1305.NonceSizeX)
	if err != nil {
		return nil, nil, err
	}
	key := argon2.IDKey([]byte(password), salt, h.KDF.Time, h.KDF.Memory, h.KDF.Parallelism, chacha20poly1305.KeySize)
	defer clear(key)
	aead, err := chacha20poly1305.NewX(key)
	return aead, nonce, err
}
func readHeader(r *bufio.Reader) (*header, error) {
	start, err := r.Peek(len(magic))
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(start, []byte("PK")) {
		return nil, nil
	}
	for _, prefix := range signatures {
		if !bytes.HasPrefix(start, []byte(prefix)) {
			continue
		}
		r.Discard(len(prefix))
		var n uint32
		if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
			return nil, err
		}
		if n == 0 || n > 64<<10 {
			return nil, errors.New("invalid encrypted backup header")
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, err
		}
		var h header
		if err := json.Unmarshal(body, &h); err != nil {
			return nil, err
		}
		if h.Version != 1 || h.Mode != "encrypted" {
			return nil, errors.New("unsupported backup version or mode")
		}
		return &h, nil
	}
	return nil, errors.New("unrecognized backup format")
}
func Encrypted(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h, err := readHeader(bufio.NewReader(f))
	return h != nil, err
}
func exportPath(path, password string) (string, error) {
	if strings.TrimSpace(path) == "" || os.IsPathSeparator(path[len(path)-1]) {
		return "", errors.New("missing backup destination")
	}
	if filepath.Ext(path) == "" {
		path += Extension
	}
	if !strings.EqualFold(filepath.Ext(path), Extension) {
		return "", fmt.Errorf("backup extension must be %s", Extension)
	}
	if password != "" && utf8.RuneCountInString(password) < 8 {
		return "", errors.New("backup password must have at least 8 characters")
	}
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		return "", errors.New("backup destination is a directory")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return path, nil
}

// v1 要求单次认证整个 ZIP。大包使用临时文件映射，避免在 Go 堆上
// 分配与备份等大的连续内存。预留标签空间供 Seal 原地加密。
const heapPayloadLimit = 32 << 20

func readPayload(ctx context.Context, r io.Reader, n int64, extra int) ([]byte, func(), error) {
	if extra < 0 || extra > chacha20poly1305.Overhead || n < 0 || n > int64(^uint(0)>>1)-int64(extra) {
		return nil, nil, errors.New("invalid backup size")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	size := int(n) + extra
	if size <= heapPayloadLimit {
		data := make([]byte, int(n), size)
		if _, err := io.ReadFull(ctxReader{ctx, r}, data); err != nil {
			clear(data)
			return nil, nil, err
		}
		return data, func() { clear(data[:cap(data)]) }, nil
	}
	// 先完整写入文件再映射，空间不足时在写入阶段返回错误。
	f, err := os.CreateTemp("", "vitropaste-payload-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { f.Close(); os.Remove(f.Name()) }
	if _, err = io.CopyN(f, ctxReader{ctx, r}, n); err == nil && extra > 0 {
		_, err = f.Write(make([]byte, extra))
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	data, unmap, err := mapPayload(f, size)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return data[:n], func() { unmap(); cleanup() }, nil
}

func writeContainer(ctx context.Context, w io.Writer, zipPath, password string) error {
	f, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()
	if password == "" {
		_, err = io.Copy(w, ctxReader{ctx, f})
		return err
	}
	h := header{Version: 1, Mode: "encrypted"}
	h.KDF.Algorithm = "argon2id"
	h.KDF.Memory = 65536
	h.KDF.Time = 3
	h.KDF.Parallelism = 1
	h.KDF.Salt = randomInts(16)
	h.Cipher.Algorithm = "xchacha20poly1305"
	h.Cipher.Nonce = randomInts(24)
	body, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if _, err = io.WriteString(w, magic); err != nil {
		return err
	}
	if err = binary.Write(w, binary.LittleEndian, uint32(len(body))); err != nil {
		return err
	}
	if _, err = w.Write(body); err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	plain, release, err := readPayload(ctx, f, info.Size(), chacha20poly1305.Overhead)
	if err != nil {
		return err
	}
	defer release()
	box, nonce, err := h.box(password)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	_, err = io.Copy(w, ctxReader{ctx, bytes.NewReader(box.Seal(plain[:0], nonce, plain, nil))})
	return err
}
func readArchive(ctx context.Context, path, password string, consume func(*zip.Reader) error) error {
	if !Accepts(path) {
		return errors.New("unknown backup extension")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	h, err := readHeader(r)
	if err != nil {
		return err
	}
	var z *zip.Reader
	if h == nil {
		if password != "" {
			return errors.New("plain backup does not use a password")
		}
		stat, err := f.Stat()
		if err != nil {
			return err
		}
		z, err = zip.NewReader(f, stat.Size())
		if err != nil {
			return err
		}
	} else {
		if password == "" {
			return errors.New("backup requires a password")
		}
		box, nonce, err := h.box(password)
		if err != nil {
			return err
		}
		pos, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err != nil {
			return err
		}
		data, release, err := readPayload(ctx, r, info.Size()-pos+int64(r.Buffered()), 0)
		if err != nil {
			return err
		}
		defer release()
		plain, err := box.Open(data[:0], nonce, data, nil)
		if err != nil {
			return errors.New("incorrect password or damaged backup")
		}
		z, err = zip.NewReader(bytes.NewReader(plain), int64(len(plain)))
		if err != nil {
			return err
		}
	}
	return consume(z)
}
