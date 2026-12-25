package live

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"io"
	"sort"
	"strings"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
)

func openMaybeGzip(data []byte) (io.Reader, func(), error) {
	if isGzipBytes(data) {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, func() {}, err
		}
		return io.LimitReader(gz, 60<<20), func() { _ = gz.Close() }, nil
	}
	return bytes.NewReader(data), func() {}, nil
}

func parseXMLTVInto(
	raw []byte,
	matcher *channelEpgMatcher,
	winStart, winEnd int64,
	dst map[string][]model.LiveEpgProgramVO,
) (int, int, error) {
	r, cleanup, err := openMaybeGzip(raw)
	if err != nil {
		return 0, 0, err
	}
	defer cleanup()

	dec := xml.NewDecoder(r)
	dec.Strict = false
	xmlIDToKeys := make(map[string][]string, 256)
	matchedChannels := 0
	matchedPrograms := 0

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return matchedChannels, matchedPrograms, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "channel":
			var ch struct {
				ID           string   `xml:"id,attr"`
				DisplayNames []string `xml:"display-name"`
			}
			if decErr := dec.DecodeElement(&ch, &se); decErr != nil {
				continue
			}
			keys := matcher.matchChannel(ch.ID, ch.DisplayNames)
			if len(keys) > 0 && strings.TrimSpace(ch.ID) != "" {
				xmlIDToKeys[ch.ID] = keys
				matchedChannels++
			}
		case "programme":
			var prog struct {
				Start   string `xml:"start,attr"`
				Stop    string `xml:"stop,attr"`
				Channel string `xml:"channel,attr"`
				Title   string `xml:"title"`
				Desc    string `xml:"desc"`
			}
			if decErr := dec.DecodeElement(&prog, &se); decErr != nil {
				continue
			}
			keys := xmlIDToKeys[prog.Channel]
			if len(keys) == 0 {
				keys = matcher.matchChannel(prog.Channel, nil)
				if len(keys) == 0 {
					continue
				}
			}
			startTS, ok := parseXMLTVTime(prog.Start)
			if !ok {
				continue
			}
			endTS, ok := parseXMLTVTime(prog.Stop)
			if !ok || endTS <= startTS {
				endTS = startTS + 3600
			}
			if endTS < winStart || startTS > winEnd {
				continue
			}
			title := strings.TrimSpace(prog.Title)
			if title == "" {
				continue
			}
			item := model.LiveEpgProgramVO{
				Start: startTS,
				End:   endTS,
				Title: truncateRunes(title, 128),
				Desc:  truncateRunes(prog.Desc, 256),
			}
			for _, k := range keys {
				dst[k] = append(dst[k], item)
			}
			matchedPrograms++
		}
	}
	return matchedChannels, matchedPrograms, nil
}

func parseXMLTVTime(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if t, err := time.Parse(epgTimeLayout, s); err == nil {
		return t.Unix(), true
	}
	if len(s) >= 14 {
		if t, err := time.ParseInLocation(epgNoTZLayout, s[:14], epgLocSH); err == nil {
			return t.Unix(), true
		}
	}
	return 0, false
}

func dedupeAndSortPrograms(list []model.LiveEpgProgramVO) []model.LiveEpgProgramVO {
	if len(list) <= 1 {
		return list
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Start != list[j].Start {
			return list[i].Start < list[j].Start
		}
		if list[i].Title != list[j].Title {
			return list[i].Title < list[j].Title
		}
		return list[i].End < list[j].End
	})
	out := make([]model.LiveEpgProgramVO, 0, len(list))
	for _, p := range list {
		// 多源合并时同一节目起始时间可能相差几十秒，按同一分钟+同标题去重
		if len(out) > 0 && out[len(out)-1].Start/60 == p.Start/60 && out[len(out)-1].Title == p.Title {
			continue
		}
		out = append(out, p)
	}
	return out
}

func getCachedEpgXMLGzip() ([]byte, bool) {
	if db.Rdb == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(db.Cxt, liveRedisOpTimeout)
	cached, err := db.Rdb.Get(ctx, config.LiveEpgXMLCacheKey).Bytes()
	cancel()
	if err != nil || !isGzipBytes(cached) {
		return nil, false
	}
	return cached, true
}

func buildEpgXMLGzipBytes() ([]byte, error) {
	if cached, ok := getCachedEpgXMLGzip(); ok {
		return cached, nil
	}
	val, err, _ := epgXMLGroup.Do("build-epg-xml", func() (any, error) {
		if cached, ok := getCachedEpgXMLGzip(); ok {
			return cached, nil
		}
		verBefore := epgIndexCache.version()
		idx := loadEpgIndex()
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, _ = io.WriteString(gz, `<?xml version="1.0" encoding="UTF-8"?>`+"\n<tv generator-info-name=\"EcoHub\">\n")
		if idx != nil {
			keys := make([]string, 0, len(idx.ByKey))
			for k := range idx.ByKey {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				name := idx.DisplayNames[k]
				if name == "" {
					name = k
				}
				_, _ = io.WriteString(gz, `  <channel id="`)
				_ = xml.EscapeText(gz, []byte(k))
				_, _ = io.WriteString(gz, `"><display-name>`)
				_ = xml.EscapeText(gz, []byte(name))
				_, _ = io.WriteString(gz, "</display-name></channel>\n")
			}
			for _, k := range keys {
				for _, p := range idx.ByKey[k] {
					start := time.Unix(p.Start, 0).In(epgLocSH).Format(epgTimeLayout)
					stop := time.Unix(p.End, 0).In(epgLocSH).Format(epgTimeLayout)
					_, _ = io.WriteString(gz, `  <programme start="`+start+`" stop="`+stop+`" channel="`)
					_ = xml.EscapeText(gz, []byte(k))
					_, _ = io.WriteString(gz, `"><title>`)
					_ = xml.EscapeText(gz, []byte(p.Title))
					_, _ = io.WriteString(gz, "</title>")
					if p.Desc != "" {
						_, _ = io.WriteString(gz, "<desc>")
						_ = xml.EscapeText(gz, []byte(p.Desc))
						_, _ = io.WriteString(gz, "</desc>")
					}
					_, _ = io.WriteString(gz, "</programme>\n")
				}
			}
		}
		_, _ = io.WriteString(gz, "</tv>\n")
		if err := gz.Close(); err != nil {
			return nil, err
		}
		out := buf.Bytes()
		if len(out) > 0 && idx != nil && idx.ProgramCount > 0 && epgIndexCache.version() == verBefore {
			epgIndexCache.writeRedisAndVerify(verBefore, config.LiveEpgXMLCacheKey, out, epgCacheTTL)
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return val.([]byte), nil
}

// BuildEpgXMLGzip 生成并缓存 gzip 压缩后的标准 XMLTV 内容，供 .gz 订阅直接透传
func (s *LiveService) BuildEpgXMLGzip() ([]byte, error) {
	return buildEpgXMLGzipBytes()
}

// BuildEpgXML 生成精简后的标准 XMLTV 内容（底层复用 gzip 缓存按需解压）
func (s *LiveService) BuildEpgXML() ([]byte, error) {
	gzData, err := buildEpgXMLGzipBytes()
	if err != nil {
		return nil, err
	}
	r, cleanup, err := openMaybeGzip(gzData)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return io.ReadAll(r)
}

// BuildEpgDIYP 输出 TVBox / 影视仓 DIYP 协议 JSON
func (s *LiveService) BuildEpgDIYP(channelName, dateStr string) map[string]any {
	ch := strings.TrimSpace(channelName)
	payload := s.GetChannelEpg(ch, dateStr)
	epgData := make([]map[string]string, 0, len(payload.Programs))
	for _, p := range payload.Programs {
		epgData = append(epgData, map[string]string{
			"start": time.Unix(p.Start, 0).In(epgLocSH).Format("15:04"),
			"end":   time.Unix(p.End, 0).In(epgLocSH).Format("15:04"),
			"title": p.Title,
		})
	}
	return map[string]any{
		"channel_name": ch,
		"date":         payload.Date,
		"epg_data":     epgData,
	}
}
