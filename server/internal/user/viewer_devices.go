package user

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"server/internal/config"
	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/model/dto"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type viewerDevice struct {
	ID string `json:"id"`
	sessionDisplay
	SignedInAt time.Time `json:"signedInAt"`
	Current    bool      `json:"current"`
}

// Device metadata is a display hint only. Never use it for authentication or session identity.
type clientDevice struct {
	Type     string `json:"type"`
	Platform string `json:"platform"`
	Model    string `json:"model"`
}

type sessionDisplay struct {
	Label      string `json:"label"`
	DeviceType string `json:"deviceType,omitempty"`
}

func sessionLabel(agent string, client *clientDevice) string {
	display := describeSession(agent, client)
	encoded, _ := json.Marshal(display)
	return string(encoded)
}

func readSessionLabel(raw string) sessionDisplay {
	if raw == "" {
		return sessionDisplay{Label: "未知设备"}
	}
	var display sessionDisplay
	if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &display) == nil && display.Label != "" {
		return display
	}
	// Sessions created before structured labels stored only plain text.
	return sessionDisplay{Label: raw}
}

func describeSession(agent string, client *clientDevice) sessionDisplay {
	platform, kind := "", ""
	switch {
	case strings.Contains(agent, "AndroidTV"), strings.Contains(agent, "Android TV"):
		platform, kind = "Android TV", "tv"
	case strings.Contains(agent, "Android"):
		platform = "Android"
	case strings.Contains(agent, "iPad"):
		platform, kind = "iPadOS", "tablet"
	case strings.Contains(agent, "iPhone"):
		platform, kind = "iOS", "phone"
	case strings.Contains(agent, "Windows"):
		platform, kind = "Windows", "desktop"
	case strings.Contains(agent, "Macintosh"):
		platform, kind = "macOS", "desktop"
	case strings.Contains(agent, "Linux"):
		platform, kind = "Linux", "desktop"
	}
	name, source := "", "客户端"
	if client != nil {
		switch client.Platform {
		case "Android", "Android TV", "iOS", "iPadOS", "Windows", "macOS", "Linux", "HarmonyOS", "tvOS":
			platform = client.Platform
		}
		switch client.Type {
		case "phone", "tablet", "desktop", "tv":
			kind = client.Type
		}
		model := strings.TrimSpace(client.Model)
		if len(model) <= 128 && utf8.RuneCountInString(model) <= 48 && strings.IndexFunc(model, func(r rune) bool {
			return !unicode.IsPrint(r) || strings.ContainsRune("·<>", r)
		}) < 0 {
			name = model
		}
	} else if !strings.Contains(agent, "; wv)") {
		switch {
		case strings.Contains(agent, "Edg/"), strings.Contains(agent, "EdgA/"), strings.Contains(agent, "EdgiOS/"):
			name = "Edge"
		case strings.Contains(agent, "Firefox/"), strings.Contains(agent, "FxiOS/"):
			name = "Firefox"
		case strings.Contains(agent, "OPR/"):
			name = "Opera"
		case strings.Contains(agent, "Chrome/"), strings.Contains(agent, "CriOS/"):
			name = "Chrome"
		case strings.Contains(agent, "Safari/") && strings.Contains(agent, "Version/"):
			name = "Safari"
		case strings.HasPrefix(agent, "Mozilla/"):
			name = "浏览器"
		}
		if name != "" {
			source = "浏览器"
			if platform == "Android" && strings.Contains(agent, "Mobile") {
				kind = "phone"
			}
		}
	}
	if name == "" {
		if platform == "" {
			return sessionDisplay{Label: "未知设备 · 未知客户端", DeviceType: kind}
		}
		return sessionDisplay{Label: platform + " 设备 · 客户端", DeviceType: kind}
	}
	if platform != "" {
		name += " · " + platform
	}
	if name != "浏览器" && !strings.HasPrefix(name, "浏览器 · ") {
		name += " · " + source
	}
	return sessionDisplay{Label: name, DeviceType: kind}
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
		devices = append(devices, viewerDevice{
			ID: tokenDigest(digest), sessionDisplay: readSessionLabel(labels[digest]), Current: digest == current,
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
