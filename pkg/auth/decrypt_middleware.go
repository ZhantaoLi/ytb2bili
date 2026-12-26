package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const maxDecryptMiddlewareBodyBytes = 2 * 1024 * 1024

// DecryptCookies 解密 cookies 中间件
// 从请求体的 meta 字段提取加密的 cookies，解密后存入 context
func DecryptCookies(decryptKey string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost && c.Request.Method != http.MethodPut {
			c.Next()
			return
		}

		// 限制请求体读取大小，防止超大请求体 OOM
		limited := io.LimitReader(c.Request.Body, maxDecryptMiddlewareBodyBytes+1)
		bodyBytes, err := io.ReadAll(limited)
		if err != nil {
			log.Printf("⚠️ 读取解密请求体失败: %v", err)
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"code": 400, "message": "读取请求体失败"})
			return
		}
		if len(bodyBytes) > maxDecryptMiddlewareBodyBytes {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"code": 413, "message": "请求体超过大小限制"})
			return
		}
		if len(bodyBytes) == 0 {
			c.Next()
			return
		}

		// 恢复请求体供后续 handler 使用
		c.Request.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

		var data map[string]interface{}
		if err := json.Unmarshal(bodyBytes, &data); err != nil {
			c.Next()
			return
		}

		if encryptedCookies, ok := data["meta"].(string); ok && encryptedCookies != "" {
			decryptedCookies, err := decryptData(encryptedCookies, decryptKey)
			if err != nil {
				log.Printf("❌ 解密请求体 meta 失败: %v", err)
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"code": 400, "message": "加密 cookies 解密失败"})
				return
			}
			c.Set("decryptedCookies", decryptedCookies)
		}

		c.Next()
	}
}

// decryptData 使用 AES-256-GCM 解密数据（优先 SHA-256 派生密钥，兼容旧版重复填充密钥）
func decryptData(encryptedBase64 string, keyStr string) (string, error) {
	combined, err := base64.StdEncoding.DecodeString(encryptedBase64)
	if err != nil {
		return "", fmt.Errorf("base64 解码失败: %w", err)
	}

	shaKey := sha256.Sum256([]byte(keyStr))
	if plaintext, decErr := openAESGCM(shaKey[:], combined); decErr == nil {
		return plaintext, nil
	}

	// 兼容旧版客户端密钥填充
	legacyKey := []byte(strings.Repeat(keyStr+"0", 32)[:32])
	return openAESGCM(legacyKey, combined)
}

func openAESGCM(key, combined []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("创建 cipher 失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("创建 GCM 失败: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(combined) < nonceSize {
		return "", fmt.Errorf("密文长度不足")
	}
	plaintext, err := gcm.Open(nil, combined[:nonceSize], combined[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("解密失败: %w", err)
	}
	return string(plaintext), nil
}
