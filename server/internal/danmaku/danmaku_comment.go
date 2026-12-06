package danmaku

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"server/internal/model"
)

func danmakuSniffBudget(cfg model.DanmakuConfig) time.Duration {
	if strings.TrimSpace(cfg.ApiURL) != "" {
		return 35 * time.Second
	}
	return 26 * time.Second
}

func danmakuSearchTimeout(cfg model.DanmakuConfig) time.Duration {
	if strings.TrimSpace(cfg.ApiURL) != "" {
		return 15 * time.Second
	}
	return 8 * time.Second
}

func danmakuCommentTimeout(cfg model.DanmakuConfig) time.Duration {
	if strings.TrimSpace(cfg.ApiURL) != "" {
		return 25 * time.Second
	}
	return 18 * time.Second
}

func loadDandanplayComments(ctx context.Context, cfg model.DanmakuConfig, baseURL string, episodeID int64) ([]model.DanmakuItem, error) {
	apiPath := fmt.Sprintf("/api/v2/comment/%d", episodeID)
	apiURL := fmt.Sprintf("%s/comment/%d?withRelated=true&chConvert=1", baseURL, episodeID)
	req, err := http.NewRequestWithContext(ctx, "GET", apiURL, nil)
	if err != nil {
		return nil, &danmakuUpstreamError{reason: "弹幕接口地址无效"}
	}
	req.Header.Set("User-Agent", "EcoHub-Client/3.0")
	req.Header.Set("Accept", "application/json")
	signDandanplayRequest(req, cfg.AppID, cfg.AppSecret, apiPath)

	client, err := danmakuHTTPClient(danmakuCommentTimeout(cfg), apiURL)
	if err != nil {
		log.Printf("[Danmaku] 读取网络代理配置失败 err=%v", err)
		return nil, errProxyConfig
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[Danmaku] 请求弹幕详情失败 episodeID=%d err=%v", episodeID, err)
		return nil, requestFailure(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("[Danmaku] 获取弹幕内容失败 status=%d", resp.StatusCode)
		return nil, statusFailure(resp.StatusCode, strings.TrimSpace(cfg.ApiURL) == "")
	}

	body, err := readLimitedDanmakuBody(resp.Body)
	if err != nil {
		return nil, requestFailure(err)
	}

	var res struct {
		Comments []struct {
			P string `json:"p"` // "time,mode,color,user"
			M string `json:"m"` // 弹幕文字
		} `json:"comments"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, &danmakuUpstreamError{reason: "弹幕接口返回的内容无法解析"}
	}
	if len(res.Comments) == 0 {
		return nil, nil
	}

	items := make([]model.DanmakuItem, 0, len(res.Comments))
	for _, c := range res.Comments {
		if c.M == "" {
			continue
		}
		parts := strings.Split(c.P, ",")
		if len(parts) < 3 {
			continue
		}
		t, err := strconv.ParseFloat(parts[0], 64)
		if err != nil || t < 0 || t > 86400 {
			continue
		}
		modeVal, _ := strconv.Atoi(parts[1])
		colorInt, colorErr := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)

		mode := 0 // scroll
		if modeVal == 5 {
			mode = 1 // top
		} else if modeVal == 4 {
			mode = 2 // bottom
		}

		color := "#ffffff"
		if colorErr == nil && colorInt >= 0 && colorInt <= 0xffffff {
			color = fmt.Sprintf("#%06x", colorInt)
		}

		items = append(items, model.DanmakuItem{
			Text:  c.M,
			Time:  t,
			Color: color,
			Mode:  mode,
		})
	}
	return thinDanmaku(items), nil
}

// thinDanmaku 去掉同一时刻的重复句，再把仍挤在同一时刻的句子匀开。不限每秒条数。
func thinDanmaku(items []model.DanmakuItem) []model.DanmakuItem {
	const maxIn = 30000
	if len(items) > maxIn {
		items = items[:maxIn]
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Time < items[j].Time })
	seen := map[string]struct{}{}
	out := make([]model.DanmakuItem, 0, len(items))
	for _, it := range items {
		key := fmt.Sprintf("%d\n%s", int(it.Time*10), strings.TrimSpace(it.Text))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, it)
	}
	spreadSameMoment(out)
	return out
}

// spreadSameMoment 把同一时刻的句子摊到下一时刻之前，最多占满 1 秒。
// 弹幕源只给整秒时，不摊开就会在同一帧一起出发，屏上排成一竖条。
func spreadSameMoment(items []model.DanmakuItem) {
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].Time == items[i].Time {
			j++
		}
		if n := j - i; n > 1 {
			end := items[i].Time + 1
			if j < len(items) && items[j].Time < end {
				end = items[j].Time
			}
			span := end - items[i].Time
			for k := 1; k < n; k++ {
				items[i+k].Time += span * float64(k) / float64(n)
			}
		}
		i = j
	}
}
