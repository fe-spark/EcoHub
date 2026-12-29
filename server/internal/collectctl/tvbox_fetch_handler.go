package collectctl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"server/internal/model/dto"
	"server/internal/repobase"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
)

const (
	tvboxFetchTimeout      = 12 * time.Second
	maxTVBoxFetchBytes     = 2 * 1024 * 1024
	maxTVBoxFetchRedirects = 5
	tvboxFetchUserAgent    = "okhttp/3.12.11"
)

type tvboxFetchRequest struct {
	URL      string `json:"url"`
	UseProxy bool   `json:"useProxy"`
}

// FetchTVBoxConfig 安全代拉外部 TVBox 单仓订阅内容，供前端复用统一解析与预览逻辑。
func (h *CollectHandler) FetchTVBoxConfig(c *gin.Context) {
	var req tvboxFetchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		dto.Failed("请求参数异常", c)
		return
	}
	targetURL := strings.TrimSpace(req.URL)
	if !utils.IsSafeOutboundURL(targetURL) {
		dto.Failed("订阅地址格式异常或禁止访问内网地址", c)
		return
	}

	proxyURL := ""
	if req.UseProxy {
		ok, resolved, err := repobase.ResolveSpiderProxy()
		if err != nil {
			dto.Failed(err.Error(), c)
			return
		}
		if !ok || strings.TrimSpace(resolved) == "" {
			dto.Failed("全局代理或采集代理模块未开启", c)
			return
		}
		proxyURL = resolved
	}

	content, finalURL, contentType, err := fetchTVBoxContent(c.Request.Context(), targetURL, proxyURL)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	dto.Success(gin.H{
		"content":     content,
		"finalUrl":    finalURL,
		"contentType": contentType,
	}, "拉取成功", c)
}

func fetchTVBoxContent(parent context.Context, targetURL, proxyURL string) (string, string, string, error) {
	ctx, cancel := context.WithTimeout(parent, tvboxFetchTimeout)
	defer cancel()

	client := &http.Client{
		Transport: utils.GetOrCreateProxyTransport(proxyURL),
		Timeout:   tvboxFetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxTVBoxFetchRedirects {
				return errors.New("重定向次数过多")
			}
			if !utils.IsSafeOutboundURL(req.URL.String()) {
				return errors.New("禁止重定向到内网或非法地址")
			}
			return nil
		},
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", "", "", fmt.Errorf("构造请求失败: %w", err)
	}
	// 使用 TVBox 客户端常用 UA，兼容仅对客户端返回 JSON 的订阅地址。
	httpReq.Header.Set("User-Agent", tvboxFetchUserAgent)
	httpReq.Header.Set("Accept", "application/json, text/plain, */*")

	resp, err := client.Do(httpReq)
	if err != nil {
		return "", "", "", fmt.Errorf("拉取订阅地址失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("订阅地址返回 HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTVBoxFetchBytes+1))
	if err != nil {
		return "", "", "", fmt.Errorf("读取响应内容失败: %w", err)
	}
	if len(body) > maxTVBoxFetchBytes {
		return "", "", "", errors.New("响应内容超过 2MB 上限，已拒绝读取")
	}

	finalURL := targetURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return string(body), finalURL, resp.Header.Get("Content-Type"), nil
}
