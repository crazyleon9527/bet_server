package password

import "golang.org/x/crypto/bcrypt"

// Hash 使用 bcrypt 对密码进行哈希
// cost 参数是哈希的成本，值越高越安全，但计算时间也越长。推荐值为 10 或 12。
func Hash(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	return string(bytes), err
}

// Check 检查提供的密码是否与哈希匹配
func Check(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil // 如果 err 为 nil，表示密码匹配
}
