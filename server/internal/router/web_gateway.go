package router

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"server/internal/config"
	"server/internal/infra/syslog"
)

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

// NewWebGatewayHandler 构建统一入口处理器：/api/* 直达 Go 业务路由，其余请求流式反代至前端上游（Next.js）。
func NewWebGatewayHandler(apiHandler http.Handler, webUpstream string) (http.Handler, error) {
	if apiHandler == nil {
		return nil, errors.New("apiHandler 不能为空")
	}
	raw := strings.TrimSpace(webUpstream)
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return nil, fmt.Errorf("无效的 WEB_UPSTREAM 地址: %q", webUpstream)
	}

	transport := &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   128,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	proxy := &httputil.ReverseProxy{
		Transport: transport,
		// 立即刷新响应流，保证 Next.js App Router 流式渲染（Suspense）实时输出
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			trusted := config.IsTrustedProxyPeer(pr.In.RemoteAddr)
			if trusted {
				if xff := pr.In.Header["X-Forwarded-For"]; len(xff) > 0 {
					pr.Out.Header["X-Forwarded-For"] = append([]string(nil), xff...)
				}
			}
			pr.SetURL(target)
			// 保留原始访问 Host，供 Next.js 构造重定向与校验同源请求
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			if trusted {
				if xfh := strings.TrimSpace(pr.In.Header.Get("X-Forwarded-Host")); xfh != "" {
					pr.Out.Header.Set("X-Forwarded-Host", xfh)
				}
				if xfp := strings.TrimSpace(pr.In.Header.Get("X-Forwarded-Proto")); xfp != "" {
					if first, _, ok := strings.Cut(xfp, ","); ok {
						xfp = strings.TrimSpace(first)
					}
					if xfp = strings.ToLower(xfp); xfp == "http" || xfp == "https" {
						pr.Out.Header.Set("X-Forwarded-Proto", xfp)
					}
				}
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			syslog.Warnf("[Gateway] 前端上游不可用 (%s %s): %v", r.Method, r.URL.Path, err)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("前端服务启动中，请稍后刷新"))
		},
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isAPIPath(r.URL.Path) {
			apiHandler.ServeHTTP(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	}), nil
}
