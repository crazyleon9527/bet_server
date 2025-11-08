package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

// visitor 存储每个访问者的限流器
type visitor struct {
	limiter  *rate.Limiter
	lastSeen uint64 // 使用 UnixMilli 时间戳
}

// 全局存储，使用 sync.Map 保证并发安全
var visitors sync.Map

// init 函数会在包首次被加载时自动执行，适合启动后台任务。
func init() {
	// 在后台启动一个 goroutine 定期清理不活跃的访问者记录
	// 避免因 IP 数量过多导致内存无限增长
	go func() {
		// 创建一个每 10 分钟触发一次的定时器
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()

		for range ticker.C {
			visitors.Range(func(key, value any) bool {
				v, ok := value.(*visitor)
				// 如果类型不匹配或长时间未访问，则从 map 中删除
				if !ok || uint64(time.Now().UnixMilli())-v.lastSeen > 30*60*1000 { // 清理30分钟未活动的记录
					visitors.Delete(key)
				}
				return true
			})
		}
	}()
}

// RateLimitMiddleware 使用令牌桶算法实现速率限制
// r: 每秒可以产生的令牌数 (rate)
// b: 令牌桶的容量 (burst)
func RateLimitMiddleware(r rate.Limit, b uint64) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 使用客户端 IP 作为唯一标识
		clientIP := c.ClientIP()

		// 从 sync.Map 中获取或创建对应 IP 的限流器
		v, ok := visitors.Load(clientIP)
		if !ok {
			// 创建一个新的限流器，允许每秒 r 个请求，桶容量为 b
			limiter := rate.NewLimiter(r, int(b))
			v, _ = visitors.LoadOrStore(clientIP, &visitor{limiter: limiter, lastSeen: uint64(time.Now().UnixMilli())})
		}

		currentVisitor := v.(*visitor)
		currentVisitor.lastSeen = uint64(time.Now().UnixMilli()) // 更新最后访问时间

		// 检查是否允许本次请求
		if !currentVisitor.limiter.Allow() {
			// 使用我们封装好的、支持上下文的 logger
			logger.Warn(c.Request.Context(), "Rate limit triggered",
				zap.String("client_ip", clientIP),
				zap.String("path", c.Request.URL.Path),
				zap.Float64("limit_per_second", float64(r)),
				zap.Uint64("burst_size", b),
			)

			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code":    http.StatusTooManyRequests,
				"message": "请求过于频繁，请稍后再试",
			})
			return
		}

		c.Next()
	}
}
