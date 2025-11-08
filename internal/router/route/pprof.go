package route

import (
	"net/http/pprof"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// RegisterPprofRoutes 负责将 Go 内置的 pprof 性能监控路由注册到 Gin 引擎。
func RegisterPprofRoutes(app *gin.Engine) {

	// 创建一个 /debug/pprof 的路由组
	pprofGroup := app.Group("/debug/pprof")
	{
		// @Summary      pprof 首页
		// @Description  显示所有可用的 pprof 分析页面链接
		// @Tags         性能监控 (pprof)
		// @Produce      html
		// @Success      200 {string} html "pprof 索引页面"
		// @Router       /debug/pprof/ [get]
		pprofGroup.GET("/", gin.WrapF(pprof.Index))

		// @Summary      获取程序启动命令行
		// @Description  返回程序启动时的命令行参数
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "命令行信息"
		// @Router       /debug/pprof/cmdline [get]
		pprofGroup.GET("/cmdline", gin.WrapF(pprof.Cmdline))

		// @Summary      CPU 性能分析
		// @Description  进行 CPU 性能采样，持续时间由 seconds 参数决定 (例如: /debug/pprof/profile?seconds=30)
		// @Tags         性能监控 (pprof)
		// @Produce      application/octet-stream
		// @Param        seconds query uint64 false "采样持续时间（秒），默认为 30"
		// @Success      200 {file} file "profile.pb.gz"
		// @Router       /debug/pprof/profile [get]
		pprofGroup.GET("/profile", gin.WrapF(pprof.Profile))

		// @Summary      符号解析
		// @Description  将程序计数器地址转换为函数名
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "符号信息"
		// @Router       /debug/pprof/symbol [get]
		pprofGroup.POST("/symbol", gin.WrapF(pprof.Symbol))
		pprofGroup.GET("/symbol", gin.WrapF(pprof.Symbol))

		// @Summary      程序执行追踪
		// @Description  进行程序执行追踪，持续时间由 seconds 参数决定
		// @Tags         性能监控 (pprof)
		// @Produce      application/octet-stream
		// @Param        seconds query uint64 false "追踪持续时间（秒），默认为 1"
		// @Success      200 {file} file "trace.out"
		// @Router       /debug/pprof/trace [get]
		pprofGroup.GET("/trace", gin.WrapF(pprof.Trace))

		// @Summary      内存分配采样
		// @Description  显示当前和历史的内存分配情况
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "内存分配信息"
		// @Router       /debug/pprof/allocs [get]
		pprofGroup.GET("/allocs", gin.WrapF(pprof.Handler("allocs").ServeHTTP))

		// @Summary      阻塞操作采样
		// @Description  显示导致 goroutine 阻塞的操作
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "阻塞操作信息"
		// @Router       /debug/pprof/block [get]
		pprofGroup.GET("/block", gin.WrapF(pprof.Handler("block").ServeHTTP))

		// @Summary      Goroutine 列表
		// @Description  显示当前所有 goroutine 的堆栈追踪
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "Goroutine 列表"
		// @Router       /debug/pprof/goroutine [get]
		pprofGroup.GET("/goroutine", gin.WrapF(pprof.Handler("goroutine").ServeHTTP))

		// @Summary      堆内存采样
		// @Description  显示当前堆内存的对象分配情况
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "堆内存信息"
		// @Router       /debug/pprof/heap [get]
		pprofGroup.GET("/heap", gin.WrapF(pprof.Handler("heap").ServeHTTP))

		// @Summary      互斥锁竞争采样
		// @Description  显示导致锁竞争的堆栈追踪
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "互斥锁竞争信息"
		// @Router       /debug/pprof/mutex [get]
		pprofGroup.GET("/mutex", gin.WrapF(pprof.Handler("mutex").ServeHTTP))

		// @Summary      线程创建采样
		// @Description  显示创建新操作系统线程的堆栈追踪
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "线程创建信息"
		// @Router       /debug/pprof/threadcreate [get]
		pprofGroup.GET("/threadcreate", gin.WrapF(pprof.Handler("threadcreate").ServeHTTP))

		// @Summary      抓取引擎信息
		// @Description  抓取引擎信息
		// @Tags         性能监控 (pprof)
		// @Produce      text/plain
		// @Success      200 {string} string "抓取引擎信息"
		// @Router       /debug/pprof/metrics [get]
		pprofGroup.GET("/metrics", gin.WrapH(promhttp.Handler()))
	}
}
