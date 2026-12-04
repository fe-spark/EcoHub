package danmaku

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	epNumRe        = regexp.MustCompile(`\d{1,4}`)
	explicitEnEpRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:ep?|episode)\s*0*([0-9]{1,4})(?:$|[^a-z0-9])`)
	previewEpRe    = regexp.MustCompile(`(?i)(?:^|[\s_\-【\[(\d集话期回])(?:pv|trailer|预告片?|花絮|片花|先导片?|彩蛋|幕后)(?:$|[\s_\-0-9】\]):：])`)
	nonMainEpRe    = regexp.MustCompile(`(?i)(?:^|[\s_\-【\[(\d集话期回])(?:sp|ova|oad|番外)(?:$|[\s_\-0-9】\]):：])`)
	extraMarkRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:sp|ova|oad)(?:[^a-z0-9]|$)|预告|花絮|片花|先导片|彩蛋|幕后|番外|特别篇`)
	epNoiseStripRe = regexp.MustCompile(`(?i)(?:[\[【(]\s*(?:19|20)\d{2}\s*[\]】)]|\b(?:2160|1080|720|480)[pi]?\b|\b[48]k\b|[hx]26[45])`)
)

var episodeUnitKind = map[rune]struct{}{
	'集': {},
	'话': {},
	'期': {},
	'回': {},
}

func findEpisodeInAnime(anime dandanAnime, targetEpisode int) (dandanEpisode, bool) {
	if targetEpisode <= 0 {
		targetEpisode = 1
	}
	for _, ep := range anime.Episodes {
		if parseEpisodeNumber(ep.EpisodeTitle) == targetEpisode {
			return ep, true
		}
	}
	// 电影等单正片条目常无集号（如“正片”“全集”），仅在 targetEpisode==1 且唯一分集非预告/非番外且无其他集号时允许命中
	if targetEpisode == 1 && len(anime.Episodes) == 1 {
		ep := anime.Episodes[0]
		if !isNonFeatureEpisode(ep.EpisodeTitle) && parseEpisodeNumber(ep.EpisodeTitle) == 0 {
			return ep, true
		}
	}
	return dandanEpisode{}, false
}

func isNonFeatureEpisode(raw string) bool {
	norm := normalizeDanmakuText(raw)
	if norm == "" {
		return false
	}
	return previewEpRe.MatchString(norm) || nonMainEpRe.MatchString(norm)
}

func parseEpisodeNumber(raw string) int {
	norm := normalizeDanmakuText(raw)
	if norm == "" {
		return 0
	}
	if extraMarkRe.MatchString(norm) || previewEpRe.MatchString(norm) || nonMainEpRe.MatchString(norm) {
		return 0
	}
	// 「第」+ 数字 + 集/话/期/回。数字解析复用续作编号的同一套，中文数字不必另写一张表。
	if n, ok := parseMarkedEpisode(norm); ok {
		return n
	}
	if m := explicitEnEpRe.FindStringSubmatch(norm); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 2000 {
			return n
		}
	}

	cleaned := epNoiseStripRe.ReplaceAllString(norm, " ")
	indices := epNumRe.FindAllStringIndex(cleaned, -1)
	result := 0
	for _, loc := range indices {
		start, end := loc[0], loc[1]
		numStr := cleaned[start:end]
		num, err := strconv.Atoi(numStr)
		if err != nil || num <= 0 || num > 2000 {
			continue
		}
		if end < len(cleaned) {
			after := cleaned[end]
			if after == 'p' || after == 'k' {
				continue
			}
		}
		if start > 0 {
			before := cleaned[start-1]
			if before == 'p' || before == 'k' {
				continue
			}
		}
		result = num
	}
	return result
}

func parseMarkedEpisode(norm string) (int, bool) {
	runes := []rune(norm)
	for i, r := range runes {
		if r != '第' {
			continue
		}
		rest := runes[i+1:]
		unitAt := -1
		for idx, ch := range rest {
			if _, isUnit := episodeUnitKind[ch]; isUnit {
				unitAt = idx
				break
			}
		}
		if unitAt <= 0 {
			continue
		}
		numRaw := strings.ReplaceAll(string(rest[:unitAt]), " ", "")
		n, ok := parseChineseOrArabicInt(numRaw)
		if ok && n > 0 && n <= 2000 {
			return n, true
		}
	}
	return 0, false
}
