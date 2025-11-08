package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
)

// EncryptWithAESGCM 使用 AES-GCM 加密数据
// secretKey 必须是 16, 24, 或 32 字节，对应 AES-128, AES-192, AES-256
func EncryptWithAESGCM(plaintext []byte, secretKey string) (string, error) {
	key := []byte(secretKey)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	// Nonce 是一个随机数，每次加密都必须不同
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	// Seal 会将 nonce 附加在密文的开头
	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return hex.EncodeToString(ciphertext), nil
}

// DecryptWithAESGCM 使用 AES-GCM 解密数据
func DecryptWithAESGCM(ciphertextHex string, secretKey string) ([]byte, error) {
	key := []byte(secretKey)

	ciphertext, err := hex.DecodeString(ciphertextHex)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		// 常见错误：密钥不匹配或密文被篡改
		return nil, err
	}

	return plaintext, nil
}
