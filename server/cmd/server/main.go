package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"server/internal/admin/upgrade"
	"server/internal/analytics"
	"server/internal/bootstrap"
	"server/internal/collect"
	"server/internal/config"
	"server/internal/film/catalog"
	filmsnapshot "server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/infra/syslog"
	"server/internal/notify"
	"server/internal/portal"
	"server/internal/router"
	"server/internal/sourcecatalog"
	"server/internal/user"

	"github.com/gin-gonic/gin"
)

func init() {
	if config.IsUpgradeHelper() {
		return
	}
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	setupLogging()
	if err := waitForRedis(30, 2*time.Second); err != nil {
		panic(err)
	}
	if err := waitForMySQL(30, 2*time.Second); err != nil {
		panic(err)
	}
}

func setupLogging() {
	if err := syslog.Init(); err != nil {
		// Init 失败时仍打到 stdout，避免完全静默
		log.SetOutput(os.Stdout)
		log.Printf("[Init] 系统日志初始化失败: %v", err)
		return
	}
	// 级别在写入时确定：默认 log/gin 输出为 INFO；gin 错误流为 ERROR。
	// syslog.Writer 内部已镜像 stdout + 落盘，勿再套 MultiWriter 以免双写。
	log.SetOutput(syslog.Writer())
	gin.DefaultWriter = syslog.Writer()
	gin.DefaultErrorWriter = syslog.LevelWriter(syslog.LevelError)
}

func waitForRedis(maxRetries int, interval time.Duration) error {
	var err error
	for i := 1; i <= maxRetries; i++ {
		err = db.InitRedisConn()
		if err == nil {
			log.Printf("[Init] Redis 连接成功 (第 %d 次尝试)", i)
			return nil
		}
		log.Printf("[Init] Redis 连接失败 (%d/%d): %v", i, maxRetries, err)
		time.Sleep(interval)
	}
	return fmt.Errorf("Redis 连接失败，已重试 %d 次: %w", maxRetries, err)
}

func waitForMySQL(maxRetries int, interval time.Duration) error {
	var err error
	for i := 1; i <= maxRetries; i++ {
		err = db.InitMysql()
		if err == nil {
			log.Printf("[Init] MySQL 连接成功 (第 %d 次尝试)", i)
			return nil
		}
		log.Printf("[Init] MySQL 连接失败 (%d/%d): %v", i, maxRetries, err)
		time.Sleep(interval)
	}
	return fmt.Errorf("MySQL 连接失败，已重试 %d 次: %w", maxRetries, err)
}

func main() {
	if config.IsUpgradeHelper() {
		if err := upgrade.RunUpgradeHelper(os.Args[1:]); err != nil {
			log.SetOutput(os.Stderr)
			log.Fatal(err)
		}
		return
	}
	start()
}

func start() {
	log.Printf("[Init] EcoHub server version=%s", config.Version)
	router.MarkServerStarting()
	bootstrap.Wire()

	db.StartRedisHealthCheck()
	db.StartMysqlHealthCheck()

	r := router.SetupRouter()
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%s", config.ListenerPort),
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		log.Fatalf("[Init] HTTP 监听失败: %v", err)
	}
	log.Printf("[Init] EcoHub HTTP server listening on :%s (initializing)", config.ListenerPort)
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[Shutdown] HTTP 服务异常退出: %v", err)
		}
	}()

	if err := bootstrap.InitSvc.DefaultDataInit(); err != nil {
		log.Fatalf("[Init] 初始化失败: %v", err)
	}
	if err := sourcecatalog.RefreshCollectSourceCatalog(); err != nil {
		log.Fatalf("[Init] 采集站目录加载失败: %v", err)
	}
	filmsnapshot.WaitActiveFilmSearchIndexBuilt()
	router.MarkServerReady()
	log.Printf("[Init] EcoHub server ready")

	upgrade.StartReleasePoller()
	analytics.Start()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[Init] 启动预热首页缓存发生异常: %v", r)
			}
		}()
		bootstrap.RunHomeAutoSync()
		if primary := sourcecatalog.CurrentPrimarySource(); primary != nil {
			if _, err := portal.IndexSvc.IndexPage(primary.Id); err == nil {
				log.Printf("[Init] 首页数据缓存预热完成 primary=%s", primary.Name)
			}
		}
	}()
	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	catalog.StartCrossSourceBackgroundTasks(bgCtx, collect.IsCollecting)
	go user.RunViewerCleanup(bgCtx)

	// 退出信号
	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, os.Interrupt, syscall.SIGTERM)
	<-stopCh
	router.MarkServerStopping()
	bgCancel()
	log.Printf("[Shutdown] 收到退出信号，开始快速退出")

	// 1. 先以短超时优雅排空常规请求，超时后强制关闭长连接
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("[Shutdown] HTTP 平滑关闭超时，强制断开残留连接: %v", err)
		_ = srv.Close()
	}
	shutdownCancel()

	// 2. 停止采集任务与通知轮询，再排空 analytics 内存统计队列并关闭底层连接
	collect.StopAllCollect("进程退出，停止采集")
	notify.NotifySvc.StopBotPoller()
	analytics.Shutdown(1500 * time.Millisecond)
	if db.Rdb != nil {
		_ = db.Rdb.Close()
	}
	if db.Mdb != nil {
		if sqlDB, sqlErr := db.Mdb.DB(); sqlErr == nil && sqlDB != nil {
			_ = sqlDB.Close()
		}
	}

	log.Printf("[Shutdown] 退出完成")
}
