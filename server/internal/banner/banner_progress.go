package banner

import (
	"sync"
	"time"
)

const bannerProgressRetain = 10 * time.Second

// BannerTaskProgress 首页轮播排片与后台 TMDB 刮削的实时进度（按采集站隔离）。
type BannerTaskProgress struct {
	SourceId  string `json:"sourceId"`
	Phase     string `json:"phase"` // "idle" | "arranging" | "scraping" | "done" | "error"
	Total     int    `json:"total"`
	Current   int    `json:"current"`
	Scraped   int    `json:"scraped"`
	Linked    int    `json:"linked"`
	Failed    int    `json:"failed"`
	Message   string `json:"message,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
}

var bannerProg = struct {
	mu       sync.Mutex
	states   map[string]BannerTaskProgress
	nextID   int
	watchers map[int]bannerProgressWatcher
}{
	states:   make(map[string]BannerTaskProgress),
	watchers: make(map[int]bannerProgressWatcher),
}

type bannerProgressWatcher struct {
	sourceID string
	fn       func(BannerTaskProgress)
}

func publishBannerProgress(p BannerTaskProgress) {
	if p.SourceId == "" {
		return
	}
	if p.UpdatedAt == 0 {
		p.UpdatedAt = time.Now().UnixMilli()
	}
	bannerProg.mu.Lock()
	if p.Phase == "" || p.Phase == "idle" {
		p.Phase = "idle"
		delete(bannerProg.states, p.SourceId)
	} else {
		bannerProg.states[p.SourceId] = p
	}
	watchers := make([]func(BannerTaskProgress), 0, len(bannerProg.watchers))
	for _, w := range bannerProg.watchers {
		if w.sourceID == p.SourceId {
			watchers = append(watchers, w.fn)
		}
	}
	bannerProg.mu.Unlock()
	for _, fn := range watchers {
		fn(p)
	}
}

func clearBannerProgress(sourceID string) {
	if sourceID == "" {
		return
	}
	publishBannerProgress(BannerTaskProgress{
		SourceId: sourceID,
		Phase:    "idle",
	})
}

func publishBannerScrapeProgress(sourceID, phase string, stats bannerTMDBStats) {
	publishBannerProgress(BannerTaskProgress{
		SourceId: sourceID,
		Phase:    phase,
		Total:    stats.Total,
		Current:  stats.Linked + stats.Skipped + stats.Scraped + stats.Miss + stats.Failed,
		Scraped:  stats.Scraped,
		Linked:   stats.Linked,
		Failed:   stats.Miss + stats.Failed,
	})
}

// GetBannerProgress 获取指定采集站当前轮播排片/刮削进度快照。
func GetBannerProgress(sourceID string) BannerTaskProgress {
	if sourceID == "" {
		return BannerTaskProgress{Phase: "idle"}
	}
	bannerProg.mu.Lock()
	defer bannerProg.mu.Unlock()
	p, ok := bannerProg.states[sourceID]
	if !ok {
		return BannerTaskProgress{SourceId: sourceID, Phase: "idle"}
	}
	if (p.Phase == "done" || p.Phase == "error") && time.Since(time.UnixMilli(p.UpdatedAt)) > bannerProgressRetain {
		delete(bannerProg.states, sourceID)
		return BannerTaskProgress{SourceId: sourceID, Phase: "idle"}
	}
	return p
}

// WatchBannerProgress 订阅指定采集站后续轮播排片/刮削进度变化，返回取消订阅函数。
func WatchBannerProgress(sourceID string, fn func(BannerTaskProgress)) func() {
	if fn == nil || sourceID == "" {
		return func() {}
	}
	bannerProg.mu.Lock()
	bannerProg.nextID++
	id := bannerProg.nextID
	bannerProg.watchers[id] = bannerProgressWatcher{sourceID: sourceID, fn: fn}
	bannerProg.mu.Unlock()
	return func() {
		bannerProg.mu.Lock()
		delete(bannerProg.watchers, id)
		bannerProg.mu.Unlock()
	}
}
