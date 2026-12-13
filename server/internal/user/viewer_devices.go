package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"server/internal/config"
	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/model/dto"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type viewerDevice struct {
	ID         string    `json:"id"`
	Label      string    `json:"label"`
	SignedInAt time.Time `json:"signedInAt"`
	Current    bool      `json:"current"`
}

func browserSessionLabel(agent string) string {
	browser := "浏览器"
	switch {
	case strings.Contains(agent, "Edg"):
		browser = "Edge"
	case strings.Contains(agent, "Firefox") || strings.Contains(agent, "FxiOS"):
		browser = "Firefox"
	case strings.Contains(agent, "Chrome") || strings.Contains(agent, "CriOS"):
		browser = "Chrome"
	case strings.Contains(agent, "Safari"):
		browser = "Safari"
	}
	switch {
	case strings.Contains(agent, "Android"):
		return browser + " · Android"
	case strings.Contains(agent, "iPhone") || strings.Contains(agent, "iPad"):
		return browser + " · iOS"
	case strings.Contains(agent, "Windows"):
		return browser + " · Windows"
	case strings.Contains(agent, "Macintosh"):
		return browser + " · macOS"
	case strings.Contains(agent, "Linux"):
		return browser + " · Linux"
	default:
		return browser
	}
}

func activeViewerSessions(ctx context.Context, id uint) ([]redis.Z, error) {
	if db.Rdb == nil {
		return nil, errors.New("登录状态不可用")
	}
	return db.Rdb.ZRevRangeByScoreWithScores(ctx, sessionKeys(id)[0], &redis.ZRangeBy{
		Min: fmt.Sprintf("(%d", time.Now().UnixMilli()), Max: "+inf",
	}).Result()
}

func (h *UserHandler) ViewerDevices(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	claims, ok := httpx.CurrentClaims(c)
	if !ok {
		dto.Failed("请先登录", c)
		return
	}
	ctx := c.Request.Context()
	devices, err := listDevices(ctx, claims.UserID, tokenDigest(httpx.ReadAuthToken(c)))
	if err != nil {
		dto.Failed("无法读取登录设备", c)
		return
	}
	dto.Success(devices, "获取成功", c)
}

func listDevices(ctx context.Context, id uint, current string) ([]viewerDevice, error) {
	sessions, err := activeViewerSessions(ctx, id)
	if err != nil {
		return nil, err
	}
	labels, err := db.Rdb.HGetAll(ctx, sessionKeys(id)[2]).Result()
	if err != nil {
		return nil, err
	}

	devices := make([]viewerDevice, 0, len(sessions))
	for _, session := range sessions {
		digest, ok := session.Member.(string)
		if !ok {
			continue
		}
		label := labels[digest]
		if label == "" {
			label = "未知设备"
		}
		devices = append(devices, viewerDevice{
			ID: tokenDigest(digest), Label: label, Current: digest == current,
			SignedInAt: time.UnixMilli(int64(session.Score)).Add(-config.AuthTokenExpires * time.Hour),
		})
	}

	return devices, nil
}

func (h *UserHandler) RemoveViewerDevice(c *gin.Context) {
	claims, ok := httpx.CurrentClaims(c)
	if !ok {
		dto.Failed("请先登录", c)
		return
	}
	ctx := c.Request.Context()
	entries, err := activeViewerSessions(ctx, claims.UserID)
	if err != nil {
		dto.Failed("无法读取登录设备", c)
		return
	}
	id := c.Param("id")
	current := tokenDigest(httpx.ReadAuthToken(c))
	var targets []any
	for _, entry := range entries {
		digest, ok := entry.Member.(string)
		if !ok || (id != "others" && tokenDigest(digest) != id) {
			continue
		}
		if digest == current && id == "others" {
			continue
		}
		if digest == current {
			dto.Failed("请使用退出登录结束当前会话", c)
			return
		}
		targets = append(targets, digest)
	}
	if len(targets) > 0 {
		if err := revokeSessions.Run(ctx, db.Rdb, sessionKeys(claims.UserID), targets...).Err(); err != nil {
			dto.Failed("无法移除登录设备，请重试", c)
			return
		}
	}
	dto.SuccessOnlyMsg("设备已退出", c)
}

func (h *UserHandler) ManagedDevices(c *gin.Context) {
	owner, err := managedViewer(c, db.Mdb.WithContext(c.Request.Context()), false)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	devices, err := listDevices(c.Request.Context(), owner.ID, tokenDigest(httpx.ReadAuthToken(c)))
	if err != nil {
		dto.Failed("无法读取登录设备", c)
		return
	}
	dto.Success(devices, "获取成功", c)
}
