package utils

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// AesEncrypt 使用随机 nonce 的 AES-256-GCM 进行认证加密（密钥经 SHA-256 派生为 32 字节）。
func AesEncrypt(keyStr string, data []byte) (string, error) {
	if keyStr == "" {
		return "", errors.New("encryption key must not be empty")
	}
	key := sha256.Sum256([]byte(keyStr))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ciphertext := gcm.Seal(nonce, nonce, data, nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// AesDecrypt 使用 AES-256-GCM 解密由 AesEncrypt 生成的密文。
func AesDecrypt(keyStr string, dataStr string) ([]byte, error) {
	if keyStr == "" {
		return nil, errors.New("encryption key must not be empty")
	}
	raw, err := base64.StdEncoding.DecodeString(dataStr)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(keyStr))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return nil, errors.New("invalid ciphertext length")
	}
	return gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
}

func Sha256(data string) string {
	hash := sha256.New()
	_, err := io.WriteString(hash, data)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func Md5(data string) string {
	md5bs := md5.Sum([]byte(data))
	return hex.EncodeToString(md5bs[:])
}
