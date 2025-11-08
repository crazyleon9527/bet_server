package crypto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"testing"
	"time"
)

// TestEncryptDecryptAESGCM 包含了对 AES-GCM 加解密流程的单元测试
func TestEncryptDecryptAESGCM(t *testing.T) {
	// 定义一个符合 AES-256 长度要求的 32 字节密钥
	validSecretKey := "a_very_secure_32_byte_secret_key" // 32 字节

	// 定义测试用的明文
	plaintext := []byte("这是一条用于测试的绝密信息")

	// 表格驱动测试 (Table-Driven Tests)
	testCases := []struct {
		name        string              // 测试案例名称
		secretKey   string              // 用于测试的加密密钥
		decryptKey  string              // 用于测试的解密密钥
		modify      func(string) string // 一个函数，用于在解密前修改密文 (模拟数据损坏)
		expectError bool                // 是否预期发生错误
	}{
		{
			name:        "正常案例 - 使用正确的密钥",
			secretKey:   validSecretKey,
			decryptKey:  validSecretKey,
			modify:      nil, // 不修改密文
			expectError: false,
		},
		{
			name:        "错误案例 - 使用错误的密钥解密",
			secretKey:   validSecretKey,                     // 使用正确的密钥加密
			decryptKey:  "another_valid_32_byte_secret_key", // 使用一个长度有效(32字节)但内容不同的密钥解密
			modify:      nil,
			expectError: true,
		},
		{
			name:        "错误案例 - 密钥长度不足",
			secretKey:   "short_key", // 密钥长度不符合 AES 要求
			decryptKey:  "short_key",
			modify:      nil,
			expectError: true,
		},
		{
			name:       "错误案例 - 密文在传输过程中被篡改",
			secretKey:  validSecretKey,
			decryptKey: validSecretKey,
			modify: func(ciphertext string) string {
				// 故意修改密文的第一个字符，模拟数据损坏
				if len(ciphertext) > 0 {
					if ciphertext[0] == 'a' {
						return "b" + ciphertext[1:]
					}
					return "a" + ciphertext[1:]
				}
				return ciphertext
			},
			expectError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// --- 加密阶段 ---
			encryptedData, err := EncryptWithAESGCM(plaintext, tc.secretKey)

			// 处理预期在加密阶段就出错的情况 (例如，密钥长度错误)
			if tc.name == "错误案例 - 密钥长度不足" {
				if err == nil {
					t.Errorf("预期在加密时因密钥长度错误而失败，但却成功了")
				}
				return // 此案例的测试到此为止
			}
			if err != nil {
				t.Fatalf("加密时发生非预期错误: %v", err)
			}

			if tc.modify != nil {
				encryptedData = tc.modify(encryptedData)
			}

			decryptedData, err := DecryptWithAESGCM(encryptedData, tc.decryptKey)
			if tc.expectError {
				if err == nil {
					t.Errorf("预期会发生错误，但解密成功了")
				}
			} else {
				if err != nil {
					t.Errorf("预期解密成功，但发生错误: %v", err)
				}
				// 验证解密后的数据是否与原始明文完全一致
				if !bytes.Equal(plaintext, decryptedData) {
					t.Errorf("解密后的数据与原始明文不符, got %s, want %s", string(decryptedData), string(plaintext))
				}
			}
		})
	}
}

// ========================================================
//                 S2S 加密请求生成脚本
// ========================================================

// TestGenerateS2SAuthRequest
// 这是一个辅助函数，用于生成 /v1/partner/auth 接口的加密请求体。
// 每次运行，它都会生成一个带有当前时间和新Nonce的有效请求。
func TestGenerateS2SAuthRequest(t *testing.T) {
	// --- 1. 定义测试数据 ---
	apiKey := "partner_a_api_key_12345"
	apiSecret := "a_very_secure_32_byte_secret_key" // 必须是32字节

	// 需要封装到加密荷载中的用户信息
	userData := struct {
		UID       uint64 `json:"uid"`
		Username  string `json:"username"`
		Nickname  string `json:"nickname"`
		Avatar    string `json:"avatar"`
		Timestamp int64  `json:"timestamp"`
		Nonce     string `json:"nonce"`
	}{
		UID:       1,
		Username:  "bobo123456",
		Nickname:  "bobo123456",
		Avatar:    "",
		Timestamp: time.Now().Unix(),   // 自动使用当前时间戳
		Nonce:     uuid.New().String(), // 自动生成唯一的随机字符串
	}

	// --- 2. 将用户信息序列化为 JSON 明文 ---
	plaintext, err := json.Marshal(userData)
	if err != nil {
		t.Fatalf("序列化用户数据失败: %v", err)
	}

	// --- 3. 使用密钥加密明文 ---
	encryptedData, err := EncryptWithAESGCM(plaintext, apiSecret)
	if err != nil {
		t.Fatalf("加密数据失败: %v", err)
	}

	// --- 4. 组装最终的请求体 ---
	finalRequest := struct {
		APIKey string `json:"apiKey"`
		Data   string `json:"data"`
	}{
		APIKey: apiKey,
		Data:   encryptedData,
	}

	// --- 5. 将最终请求体格式化为美观的 JSON 并打印到控制台 ---
	finalRequestJSON, err := json.MarshalIndent(finalRequest, "", "  ")
	if err != nil {
		t.Fatalf("序列化最终请求失败: %v", err)
	}

	// t.Logf 会在执行 go test -v 时打印日志
	fmt.Printf("\n--- S2S认证接口 (/api/partner/auth) 请求体已生成 ---\n\n%s\n\n---------------------------------------------------\n", string(finalRequestJSON))
}
